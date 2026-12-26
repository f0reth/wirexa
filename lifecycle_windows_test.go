//go:build window

// 本物のウィンドウで起動と終了を確かめる。画面にウィンドウが出るので、`task go:test:window` でだけ動く。
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const (
	wmClose        = 0x0010
	swMinimize     = 6
	ctrlBreakEvent = 1
	waitLimit      = 15 * time.Second

	// testAppName は実行ファイル名から決まるアプリ名。二重起動のロックも保存先もこの名前で決まるので、
	// ふだん使っているアプリと重ならない名前にする。ダイアログのタイトルにもなる。
	testAppName = "wirexa-window-test"
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	enumWindows     = user32.NewProc("EnumWindows")
	windowProcessID = user32.NewProc("GetWindowThreadProcessId")
	windowText      = user32.NewProc("GetWindowTextW")
	isVisible       = user32.NewProc("IsWindowVisible")
	windowRect      = user32.NewProc("GetWindowRect")
	moveWindow      = user32.NewProc("MoveWindow")
	isIconic        = user32.NewProc("IsIconic")
	showWindow      = user32.NewProc("ShowWindow")
	postMessage     = user32.NewProc("PostMessageW")
	consoleEvent    = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

	// NewCallback の枠は解放されないので、1 つを使い回す。テストは並行に動かさない。
	collected   []uintptr
	collectProc = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		collected = append(collected, hwnd)
		return 1
	})
)

// instance は起動したアプリ。操作はすべて、このプロセスのウィンドウだけに送る。
type instance struct {
	cmd    *exec.Cmd
	exited chan struct{}
}

func buildApp(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), testAppName+".exe")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return exe
}

// launch は保存先を appData にしてアプリを起動する。
func launch(t *testing.T, exe, appData string) *instance {
	t.Helper()
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "APPDATA="+appData)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	in := &instance{cmd: cmd, exited: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(in.exited)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-in.exited
	})
	return in
}

// window は title のウィンドウが出るまで待って返す。
func (in *instance) window(t *testing.T, title string) uintptr {
	t.Helper()
	for end := time.Now().Add(waitLimit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		collected = nil
		enumWindows.Call(collectProc, 0)
		for _, hwnd := range collected {
			var owner uint32
			windowProcessID.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
			if int(owner) != in.cmd.Process.Pid {
				continue
			}
			var text [256]uint16
			windowText.Call(hwnd, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
			if visible, _, _ := isVisible.Call(hwnd); visible != 0 && syscall.UTF16ToString(text[:]) == title {
				return hwnd
			}
		}
	}
	t.Fatalf("ウィンドウ %q が出ない", title)
	return 0
}

func (in *instance) wantExit(t *testing.T, code int) {
	t.Helper()
	select {
	case <-in.exited:
		if got := in.cmd.ProcessState.ExitCode(); got != code {
			t.Errorf("終了コード %d, want %d", got, code)
		}
	case <-time.After(waitLimit):
		t.Fatal("終わらない")
	}
}

func readLog(t *testing.T, appData string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(appData, testAppName, "v2", "logs", "wirexa.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func rectOf(t *testing.T, hwnd uintptr) [4]int32 {
	t.Helper()
	var rect [4]int32
	if ok, _, err := windowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 {
		t.Fatal(err)
	}
	return rect
}

func TestLifecycle(t *testing.T) {
	exe := buildApp(t)

	t.Run("close", func(t *testing.T) {
		data := t.TempDir()
		in := launch(t, exe, data)
		postMessage.Call(in.window(t, "Wirexa"), wmClose, 0, 0)
		in.wantExit(t, 0)
		if log := readLog(t, data); !strings.Contains(log, "app started") || !strings.Contains(log, "app stopped") {
			t.Errorf("後始末まで進んでいない:\n%s", log)
		}
	})

	t.Run("interrupt", func(t *testing.T) {
		data := t.TempDir()
		in := launch(t, exe, data)
		in.window(t, "Wirexa")
		// Ctrl+C は相手を選んで送れない。Go は Ctrl+Break も同じ os.Interrupt にする。
		if ok, _, err := consoleEvent.Call(ctrlBreakEvent, uintptr(in.cmd.Process.Pid)); ok == 0 {
			t.Fatal(err)
		}
		in.wantExit(t, 0)
		if log := readLog(t, data); !strings.Contains(log, "app stopped") {
			t.Errorf("後始末まで進んでいない:\n%s", log)
		}
	})

	t.Run("second instance", func(t *testing.T) {
		data := t.TempDir()
		first := launch(t, exe, data)
		hwnd := first.window(t, "Wirexa")
		showWindow.Call(hwnd, swMinimize)
		if iconic, _, _ := isIconic.Call(hwnd); iconic == 0 {
			t.Fatal("最小化できない")
		}
		launch(t, exe, data).wantExit(t, 0)
		for end := time.Now().Add(waitLimit); ; time.Sleep(10 * time.Millisecond) {
			if iconic, _, _ := isIconic.Call(hwnd); iconic == 0 {
				break
			}
			if time.Now().After(end) {
				t.Fatal("最小化したウィンドウが戻らない")
			}
		}
		if n := strings.Count(readLog(t, data), "app started"); n != 1 {
			t.Errorf("%d 回起動した", n)
		}
		postMessage.Call(hwnd, wmClose, 0, 0)
		first.wantExit(t, 0)
		// 終わった後は、また起動できる。
		again := launch(t, exe, data)
		postMessage.Call(again.window(t, "Wirexa"), wmClose, 0, 0)
		again.wantExit(t, 0)
	})

	t.Run("window state", func(t *testing.T) {
		data := t.TempDir()
		in := launch(t, exe, data)
		hwnd := in.window(t, "Wirexa")
		before := rectOf(t, hwnd)
		moveWindow.Call(hwnd, uintptr(before[0]+30), uintptr(before[1]+20), uintptr(before[2]-before[0]-60), uintptr(before[3]-before[1]-40), 1)
		want := rectOf(t, hwnd)
		if want == before {
			t.Fatal("動かせない")
		}
		postMessage.Call(hwnd, wmClose, 0, 0)
		in.wantExit(t, 0)
		in = launch(t, exe, data)
		hwnd = in.window(t, "Wirexa")
		if got := rectOf(t, hwnd); got != want {
			t.Errorf("位置と大きさ %v, want %v", got, want)
		}
		postMessage.Call(hwnd, wmClose, 0, 0)
		in.wantExit(t, 0)
	})

	t.Run("damaged data", func(t *testing.T) {
		data := t.TempDir()
		dir := filepath.Join(data, testAppName, "v2")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "wirexa.db"), []byte(strings.Repeat("garbage ", 1000)), 0o600); err != nil {
			t.Fatal(err)
		}
		in := launch(t, exe, data)
		// 知らせるダイアログを閉じると、ウィンドウが開く。
		postMessage.Call(in.window(t, testAppName), wmClose, 0, 0)
		postMessage.Call(in.window(t, "Wirexa"), wmClose, 0, 0)
		in.wantExit(t, 0)
	})

	t.Run("startup failure", func(t *testing.T) {
		data := t.TempDir()
		dir := filepath.Join(data, testAppName)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "v2"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		in := launch(t, exe, data)
		postMessage.Call(in.window(t, testAppName), wmClose, 0, 0)
		in.wantExit(t, 1)
	})
}
