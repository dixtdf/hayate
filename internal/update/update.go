// Package update implements the local, operator-initiated OpenWrt updater.
package update

import (
	"archive/zip"
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"hayate/openwrt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const DefaultURL = "https://unraid.111808.xyz:8098"
const maxBundle = 32 << 20

type Identity struct {
	Version  string `json:"version,omitempty"`
	Revision int    `json:"revision,omitempty"`
	ID       string `json:"artifact_id,omitempty"`
	SHA      string `json:"sha256,omitempty"`
}
type Artifact struct {
	ID      string `json:"id"`
	Size    int64  `json:"size"`
	SHA     string `json:"sha256"`
	URL     string `json:"download_url"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Package string `json:"package"`
	Variant string `json:"variant"`
}
type Result struct {
	Available bool     `json:"update_available"`
	Reason    string   `json:"reason"`
	Version   string   `json:"version"`
	Revision  int      `json:"revision"`
	Notes     string   `json:"notes"`
	Channel   string   `json:"channel"`
	Mandatory bool     `json:"mandatory"`
	Rollback  bool     `json:"rollback"`
	Artifact  Artifact `json:"artifact"`
}
type Client struct {
	Base, Arch, Format, State string
	HTTP                      *http.Client
}

func (c Client) request(path string, body []byte, limit int64) ([]byte, error) {
	u, e := url.Parse(c.Base)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("请设置 HTTPS 更新源根地址")
	}
	v, e := url.Parse(path)
	if e != nil || v.IsAbs() || v.Host != "" || !strings.HasPrefix(path, "/api/v1/") || v.Fragment != "" {
		return nil, errors.New("非法更新地址")
	}
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	var last error
	for i := 0; i < 3; i++ {
		if i > 0 {
			time.Sleep(time.Second << (i - 1))
		}
		method := "GET"
		if body != nil {
			method = "POST"
		}
		req, e := http.NewRequest(method, u.ResolveReference(v).String(), bytes.NewReader(body))
		if e != nil {
			return nil, e
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json; charset=utf-8")
		}
		r, e := client.Do(req)
		if e != nil {
			last = e
			continue
		}
		if r.StatusCode != 200 {
			r.Body.Close()
			last = fmt.Errorf("ReleaseHub HTTP %d", r.StatusCode)
			if r.StatusCode == 429 || r.StatusCode >= 500 {
				continue
			}
			if r.StatusCode == 404 || r.StatusCode == 409 {
				return nil, fmt.Errorf("%w，请核对架构和包类型", last)
			}
			return nil, last
		}
		data, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
		r.Body.Close()
		if e != nil {
			last = e
			continue
		}
		if int64(len(data)) > limit {
			return nil, errors.New("响应过大")
		}
		return data, nil
	}
	return nil, last
}
func (c Client) Check() (Result, error) {
	var r Result
	var local Identity
	if b, e := os.ReadFile(c.State); e == nil {
		if !utf8.Valid(b) || json.Unmarshal(b, &local) != nil || local.ID == "" || len(local.SHA) != 64 {
			return r, errors.New("本地更新记录损坏")
		}
	} else if !os.IsNotExist(e) {
		return r, e
	}
	data, _ := json.Marshal(struct {
		Identity
		Channel string `json:"channel"`
		OS      string `json:"os"`
		Arch    string `json:"arch"`
		Package string `json:"package"`
		Variant string `json:"variant"`
	}{local, "stable", "openwrt", c.Arch, "zip", c.Format})
	b, e := c.request("/api/v1/apps/hayate/update-check", data, 1<<20)
	if e != nil {
		return r, e
	}
	if !utf8.Valid(b) || json.Unmarshal(b, &r) != nil {
		return r, errors.New("无效 UTF-8 更新响应")
	}
	if r.Reason == "identity_required" {
		return r, errors.New("缺少原始安装包身份，无法判断更新")
	}
	if r.Rollback || r.Reason == "rollback" {
		return r, errors.New("通道要求回退，请手工核实安装")
	}
	a := r.Artifact
	if r.Channel != "stable" || r.Version == "" || r.Revision < 1 || a.Arch != c.Arch || a.OS != "openwrt" || a.Package != "zip" || a.Variant != c.Format || a.ID == "" || a.Size <= 0 || a.Size > maxBundle || len(a.SHA) != 64 {
		return r, errors.New("发布信息与当前设备不匹配")
	}
	if !r.Available && r.Reason != "up_to_date" {
		return r, errors.New("无法确认更新状态")
	}
	return r, nil
}

type Manifest struct {
	Version string            `json:"version"`
	Arch    string            `json:"arch"`
	Format  string            `json:"format"`
	Files   map[string]string `json:"files"`
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func unpack(file, dir string, key []byte, version, arch, format string) ([]string, error) {
	z, e := zip.OpenReader(file)
	if e != nil {
		return nil, e
	}
	defer z.Close()
	read := func(name string, max int64) ([]byte, error) {
		f, e := z.Open(name)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, max+1))
		if int64(len(b)) > max {
			return nil, errors.New("包超出限制")
		}
		return b, e
	}
	raw, e := read("manifest.json", 8192)
	if e != nil {
		return nil, e
	}
	sig, e := read("manifest.sig", 256)
	if e != nil {
		return nil, e
	}
	block, _ := pem.Decode(key)
	if block == nil {
		return nil, errors.New("缺少签名公钥")
	}
	pub, e := x509.ParsePKIXPublicKey(block.Bytes)
	if e != nil {
		return nil, e
	}
	k, ok := pub.(*ecdsa.PublicKey)
	sum := sha256.Sum256(raw)
	if !ok || !ecdsa.VerifyASN1(k, sum[:], sig) {
		return nil, errors.New("更新清单签名无效")
	}
	var m Manifest
	if !utf8.Valid(raw) || json.Unmarshal(raw, &m) != nil || m.Version != version || m.Arch != arch || m.Format != format || len(m.Files) != 2 {
		return nil, errors.New("清单不匹配")
	}
	var paths []string
	for _, pkg := range []string{"hayate-agent", "luci-app-hayate"} {
		name := pkg + "." + format
		data, e := read(name, 16<<20)
		if e != nil || digest(data) != m.Files[name] {
			return nil, fmt.Errorf("%s 文件校验失败", name)
		}
		p := filepath.Join(dir, name)
		if e = os.WriteFile(p, data, 0600); e != nil {
			return nil, e
		}
		paths = append(paths, p)
	}
	return paths, nil
}
func save(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	t, e := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if e != nil {
		return e
	}
	defer os.Remove(t.Name())
	_, e = t.Write(b)
	err := t.Close()
	if e != nil {
		return e
	}
	if err != nil {
		return err
	}
	return os.Rename(t.Name(), path)
}
func (c Client) Install(r Result, install func([]string) error) error {
	if !r.Available || r.Rollback || r.Reason == "rollback" || r.Reason == "identity_required" {
		return errors.New("没有可安装的更新")
	}
	a := r.Artifact
	if a.Size < 1 || a.Size > maxBundle {
		return errors.New("无效安装包大小")
	}
	b, e := c.request(a.URL, nil, a.Size)
	if e != nil {
		return e
	}
	if int64(len(b)) != a.Size || !strings.EqualFold(digest(b), a.SHA) {
		return errors.New("包长度或 SHA-256 不匹配")
	}
	dir, e := os.MkdirTemp("", "hayate-install-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "update.zip")
	if e = os.WriteFile(path, b, 0600); e != nil {
		return e
	}
	files, e := unpack(path, dir, openwrt.SigningKey, r.Version, c.Arch, c.Format)
	if e != nil {
		return e
	}
	if e = install(files); e != nil {
		return e
	}
	return save(c.State, Identity{r.Version, r.Revision, a.ID, a.SHA})
}
