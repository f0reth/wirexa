//go:build realwindow

// 実ウィンドウを開くので、`go test -tags realwindow ./spikes/quit` と明示したときだけ動く。
package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo/plugins/sqlite"
)

const (
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	endSessionLogoff  = 0x80000000
	ctrlBreakEvent    = 1
	waitLimit         = 15 * time.Second
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	enumWindows     = user32.NewProc("EnumWindows")
	windowProcessID = user32.NewProc("GetWindowThreadProcessId")
	isVisible       = user32.NewProc("IsWindowVisible")
	postMessage     = user32.NewProc("PostMessageW")
	sendMessage     = user32.NewProc("SendMessageW")
	consoleEvent    = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
)

// windowsOf は pid のプロセスのトップレベルウィンドウを返す。ほかのプロセスには何も送らない。
func windowsOf(pid int, visibleOnly bool) []uintptr {
	var found []uintptr
	enumWindows.Call(syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var owner uint32
		windowProcessID.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
		visible, _, _ := isVisible.Call(hwnd)
		if int(owner) == pid && (!visibleOnly || visible != 0) {
			found = append(found, hwnd)
		}
		return 1
	}), 0)
	return found
}

// endSession は、ログオフのときに OS が送るメッセージを送り、返事の直後にプロセスを終わらせる。
func endSession(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	windows := windowsOf(cmd.Process.Pid, false)
	for _, hwnd := range windows {
		if ok, _, _ := sendMessage.Call(hwnd, wmQueryEndSession, 0, endSessionLogoff); ok == 0 {
			t.Error("ログオフを拒んだ")
		}
	}
	start := time.Now()
	for _, hwnd := range windows {
		sendMessage.Call(hwnd, wmEndSession, 1, endSessionLogoff)
	}
	t.Logf("ログオフの処理 %v", time.Since(start))
	_ = cmd.Process.Kill()
}

func TestQuitPaths(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "quit.exe")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ctrlBreak := func(t *testing.T, cmd *exec.Cmd) {
		if ok, _, err := consoleEvent.Call(ctrlBreakEvent, uintptr(cmd.Process.Pid)); ok == 0 {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name  string
		args  []string
		act   func(t *testing.T, cmd *exec.Cmd)
		saved bool
		// clean は App.Run が戻り、後始末まで終わるはずか。
		clean bool
	}{
		{name: "close", saved: true, clean: true, act: func(_ *testing.T, cmd *exec.Cmd) {
			for _, hwnd := range windowsOf(cmd.Process.Pid, true) {
				postMessage.Call(hwnd, wmClose, 0, 0)
			}
		}},
		{name: "quit", args: []string{"-quit"}, saved: true, clean: true, act: func(*testing.T, *exec.Cmd) {}},
		{name: "ctrl-c", saved: true, clean: true, act: ctrlBreak},
		{name: "ctrl-c without handler", args: []string{"-signal=false"}, act: ctrlBreak},
		{name: "logoff", saved: true, act: endSession},
		{name: "kill", act: func(_ *testing.T, cmd *exec.Cmd) { _ = cmd.Process.Kill() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			journal := func() []string {
				data, _ := os.ReadFile(filepath.Join(dir, "journal.txt"))
				return strings.Split(strings.TrimSpace(string(data)), "\n")
			}
			cmd := exec.Command(exe, append(tc.args, "-dir", dir)...)
			cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan error, 1)
			go func() { exited <- cmd.Wait() }()
			for end := time.Now().Add(waitLimit); !slices.Contains(journal(), "armed"); time.Sleep(time.Millisecond) {
				if time.Now().After(end) {
					_ = cmd.Process.Kill()
					t.Fatalf("準備ができない: %v", journal())
				}
			}
			start := time.Now()
			tc.act(t, cmd)
			select {
			case err := <-exited:
				t.Logf("終了まで %v, 結果 %v", time.Since(start), err)
			case <-time.After(waitLimit):
				_ = cmd.Process.Kill()
				t.Errorf("終わらない")
			}
			t.Logf("記録: %s", strings.Join(journal(), " | "))
			if got := slices.Contains(journal(), "clean exit"); got != tc.clean && tc.name != "logoff" {
				t.Errorf("後始末まで終わった: %t, want %t", got, tc.clean)
			}

			db, err := sqlite.Open(context.Background(), filepath.Join(dir, "draft.db"), sqlite.OpenOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			check, err := db.Query(context.Background(), "PRAGMA quick_check")
			if err != nil || check.Values[0][0] != "ok" {
				t.Errorf("DB が壊れた: %v %v", check, err)
			}
			rows, err := db.Query(context.Background(), "SELECT count(*), sum(body = ?), (SELECT body FROM draft ORDER BY id DESC LIMIT 1) FROM draft", lastDraft)
			if err != nil {
				t.Fatal(err)
			}
			row := rows.Values[0]
			t.Logf("保存 %v 件, 最後 %v", row[0], row[2])
			if saved := row[0] == int64(pendingWrites+1) && row[1] == int64(1) && row[2] == lastDraft; saved != tc.saved {
				t.Errorf("下書きが順に全部保存された: %t, want %t", saved, tc.saved)
			}
		})
	}
}
