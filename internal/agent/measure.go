package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"hayate/internal/catalog"
	p "hayate/internal/protocol"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A local, administrator-configured helper supplies a valid session for this node.
// It is never configured by the controller, and its output never enters reports.
type Engine struct {
	Nodes    *catalog.Catalog
	Helper   string
	WAN      string
	Duration time.Duration
	Limit    int64
}

func (e Engine) Ready() bool {
	if !filepath.IsAbs(e.Helper) {
		return false
	}
	f, err := os.Stat(e.Helper)
	return err == nil && f.Mode().IsRegular()
}
func (e Engine) session(ctx context.Context, n catalog.Node) (string, error) {
	if !e.Ready() {
		return "", errors.New("未配置本地测速会话提供器，已保留 TCP 指标")
	}
	c, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	cmd := exec.CommandContext(c, e.Helper, n.IP, n.Port, e.WAN)
	data, err := cmd.Output()
	key := strings.TrimSpace(string(data))
	if err != nil || len(key) == 0 || len(key) > 512 || strings.ContainsAny(key, "\r\n\x00") {
		return "", errors.New("本地测速会话不可用")
	}
	return key, nil
}
func latency(ctx context.Context, d *net.Dialer, addr string, m *p.Metrics) error {
	var sum, jitter, prev float64
	ok := 0
	for i := 0; i < 4; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(180 * time.Millisecond):
			}
		}
		start := time.Now()
		conn, err := d.DialContext(ctx, "tcp4", addr)
		if err != nil {
			continue
		}
		ms := float64(time.Since(start)) / 1e6
		conn.Close()
		sum += ms
		if ok > 0 {
			jitter += math.Abs(prev - ms)
		}
		prev = ms
		ok++
	}
	loss := float64(4-ok) * 25
	m.Loss = &loss
	if ok == 0 {
		return errors.New("TCP 连接失败，请检查出口与节点")
	}
	rtt := sum / float64(ok)
	m.RTT = &rtt
	if ok > 1 {
		jitter /= float64(ok - 1)
		m.Jitter = &jitter
	}
	return nil
}
func (e Engine) Run(ctx context.Context, t p.Task) p.Metrics {
	var m p.Metrics
	n, ok := e.Nodes.ByID[t.Node]
	if !ok || !t.Mode.Valid() {
		m.Error = "未知节点或模式"
		return m
	}
	d := &net.Dialer{Timeout: 2500 * time.Millisecond}
	if err := bindWAN(d, e.WAN); err != nil {
		m.Error = err.Error()
		return m
	}
	if err := latency(ctx, d, n.Addr(), &m); err != nil {
		m.Error = err.Error()
		return m
	}
	if t.Mode == "latency" {
		return m
	}
	key, err := e.session(ctx, n)
	if err != nil {
		m.Error = err.Error()
		return m
	}
	tr := &http.Transport{DialContext: d.DialContext, DisableCompression: true, ResponseHeaderTimeout: 6 * time.Second}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, mode := range []p.Mode{"download", "upload"} {
		if t.Mode != mode && t.Mode != "full" {
			continue
		}
		rate, total, err := transfer(ctx, client, n.Addr(), key, mode, e.Duration, e.Limit)
		m.Bytes += total
		if err != nil {
			m.Error = err.Error()
			return m
		}
		if mode == "upload" {
			m.Up = rate
		} else {
			m.Down = rate
		}
	}
	return m
}
func transfer(parent context.Context, c *http.Client, addr, key string, mode p.Mode, duration time.Duration, limit int64) (float64, int64, error) {
	ctx, stop := context.WithTimeout(parent, duration)
	defer stop()
	base := "http://" + addr
	var total int64
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	if mode == "upload" {
		part, err := writer.CreateFormFile("file", "hayate.bin")
		if err != nil {
			return 0, 0, err
		}
		if _, err = io.CopyN(part, rand.Reader, min(limit, 1024*1024)); err != nil {
			return 0, 0, err
		}
		if err = writer.Close(); err != nil {
			return 0, 0, err
		}
	}
	start := time.Now()
	for ctx.Err() == nil && total < limit {
		var req *http.Request
		if mode == "download" {
			req, _ = http.NewRequestWithContext(ctx, "GET", base+"/speed/File(1G).dl?r="+strconv.FormatInt(time.Now().Unix(), 10)+"&key="+url.QueryEscape(key), nil)
		} else {
			if total+int64(upload.Len()) > limit {
				break
			}
			req, _ = http.NewRequestWithContext(ctx, "POST", base+"/speed/doAnalsLoad.do", bytes.NewReader(upload.Bytes()))
			req.Header.Set("Content-Type", writer.FormDataContentType())
			req.Header.Set("Key", "1-"+key)
		}
		resp, err := c.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			return 0, total, errors.New("带宽测试连接异常")
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			return 0, total, fmt.Errorf("节点返回 HTTP %d", resp.StatusCode)
		}
		if mode == "download" {
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			if strings.Contains(ct, "text/") || strings.Contains(ct, "json") {
				resp.Body.Close()
				return 0, total, errors.New("节点未返回测速数据")
			}
			count, err := io.Copy(io.Discard, io.LimitReader(resp.Body, limit-total))
			resp.Body.Close()
			total += count
			if ctx.Err() != nil {
				break
			}
			if err != nil || count == 0 {
				return 0, total, errors.New("下载数据不完整")
			}
		} else {
			_, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if ctx.Err() != nil {
				break
			}
			if err != nil {
				return 0, total, errors.New("上传确认失败")
			}
			total += int64(upload.Len())
		}
	}
	if parent.Err() != nil {
		return 0, total, parent.Err()
	}
	if total < 65536 {
		return 0, total, errors.New("未获得足够的有效传输数据")
	}
	return float64(total) * 8 / 1e6 / time.Since(start).Seconds(), total, nil
}
