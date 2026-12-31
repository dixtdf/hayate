package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"hayate/openwrt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const statusFile = "/tmp/hayate-release/status.json"
const platformFile = "/usr/share/hayate/platform"

type Status struct {
	Busy    bool    `json:"busy"`
	Message string  `json:"message"`
	Update  *Result `json:"update,omitempty"`
}

func installPackages(files []string, format string, gui bool) error {
	if !gui {
		files = files[:1]
	}
	run := func(tool string, args ...string) error {
		cmd := exec.Command(tool, args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			text := strings.ToValidUTF8(string(output), "")
			if len(text) > 400 {
				text = strings.ToValidUTF8(text[len(text)-400:], "")
			}
			return fmt.Errorf("%s 安装失败 %v %s", tool, err, text)
		}
		return nil
	}
	if format == "ipk" {
		return run("opkg", append([]string{"--force-reinstall", "install"}, files...)...)
	}
	keys := filepath.Join(filepath.Dir(files[0]), "keys")
	if e := os.Mkdir(keys, 0700); e != nil {
		return e
	}
	if e := os.WriteFile(filepath.Join(keys, "frp-admin.pem"), openwrt.SigningKey, 0600); e != nil {
		return e
	}
	if e := run("apk", append([]string{"verify", "--keys-dir", keys}, files...)...); e != nil {
		return e
	}
	return run("apk", append([]string{"--no-network", "--keys-dir", keys, "add"}, files...)...)
}
func perform(action, want string) (Status, error) {
	data, e := os.ReadFile(platformFile)
	if e != nil {
		return Status{}, e
	}
	fields := strings.Fields(string(data))
	if len(fields) != 3 || (fields[1] != "apk" && fields[1] != "ipk") {
		return Status{}, errors.New("无法识别安装平台")
	}
	base := DefaultURL
	if b, e := exec.Command("uci", "-q", "get", "hayate.main.releasehub").Output(); e == nil && len(strings.TrimSpace(string(b))) > 0 {
		base = strings.TrimSpace(string(b))
	}
	c := Client{base, fields[0], fields[1], "/etc/hayate/installed.json", &http.Client{Timeout: 60 * time.Second}}
	result, e := c.Check()
	if e != nil {
		return Status{}, e
	}
	answer := Status{Message: "已是最新版本", Update: &result}
	if !result.Available {
		return answer, nil
	}
	answer.Message = "可安装更新"
	if result.Reason == "initial_install" {
		answer.Message = "首次同步，请确认安装并记录本机包摘要"
	}
	if action == "check" {
		return answer, nil
	}
	if action != "install" || want == "" || result.Artifact.SHA != want {
		return Status{}, errors.New("更新内容已改变，请重新检查")
	}
	_, err := os.Stat("/usr/share/hayate/luci.version")
	e = c.Install(result, func(files []string) error { return installPackages(files, fields[1], err == nil) })
	if e != nil {
		return Status{}, e
	}
	return Status{Message: "安装成功，请刷新页面"}, nil
}
func Command(action, want string) {
	send := func(s Status) { _ = json.NewEncoder(os.Stdout).Encode(s) }
	if action == "status" {
		var s Status
		b, e := os.ReadFile(statusFile)
		if e != nil || json.Unmarshal(b, &s) != nil {
			s.Message = "尚未检查更新"
		}
		send(s)
		return
	}
	if action == "worker-check" || action == "worker-install" {
		defer os.Remove(statusFile + ".lock")
		s, e := perform(strings.TrimPrefix(action, "worker-"), want)
		if e != nil {
			s = Status{Message: e.Error()}
		}
		_ = save(statusFile, s)
		return
	}
	if action != "check" && action != "install" {
		send(Status{Message: "未知操作"})
		return
	}
	if e := os.MkdirAll(filepath.Dir(statusFile), 0700); e != nil {
		send(Status{Message: e.Error()})
		return
	}
	if e := os.Mkdir(statusFile+".lock", 0700); e != nil {
		send(Status{Busy: true, Message: "正在处理更新"})
		return
	}
	s := Status{Busy: true, Message: "正在检查更新"}
	if action == "install" {
		s.Message = "正在下载、校验和安装"
	}
	e := save(statusFile, s)
	if e == nil {
		cmd := exec.Command(os.Args[0], "update", "worker-"+action, want)
		detach(cmd)
		e = cmd.Start()
	}
	if e != nil {
		os.Remove(statusFile + ".lock")
		s = Status{Message: e.Error()}
		_ = save(statusFile, s)
	}
	send(s)
}
