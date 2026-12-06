//go:build darwin

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"gotero/internal/store"
)

const darwinTrayTestEnv = "GOTERO_TEST_DARWIN_TRAY_HELPER"

func runDarwinTrayHelperIfRequested() {
	if os.Getenv(darwinTrayTestEnv) != "1" {
		return
	}
	os.Exit(runDarwinTrayLiveCheck())
}

func runDarwinTrayLiveCheck() int {
	tmpDir, err := os.MkdirTemp("", "gotero-tray-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "tempdir: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmpDir)

	st, err := store.Open(filepath.Join(tmpDir, "gotero.db"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store: %v\n", err)
		return 1
	}
	defer st.Close()

	a := &App{st: st}
	var checkErr error

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyProhibited)
	mygo.App.WhenReady(func() {
		defer func() {
			a.destroyTray()
			mygo.App.Quit()
		}()

		a.readyTray()
		if a.tray == nil {
			checkErr = fmt.Errorf("readyTray created nil tray")
			return
		}
		item := nativeStatusItem(a.tray)
		if item == 0 {
			checkErr = fmt.Errorf("nativeStatusItem returned 0")
			return
		}
		behavior := statusItemBehavior(item)
		if behavior&nsStatusItemBehaviorRemovalAllowed == 0 {
			checkErr = fmt.Errorf("statusItem behavior=%#x missing NSStatusItemBehaviorRemovalAllowed (%#x)", behavior, nsStatusItemBehaviorRemovalAllowed)
			return
		}
		const terminationOnRemoval uintptr = 1 << 2
		if behavior&terminationOnRemoval != 0 {
			checkErr = fmt.Errorf("statusItem behavior=%#x must not set NSStatusItemBehaviorTerminationOnRemoval", behavior)
			return
		}
		if !platformTrayVisible(a.tray) || !a.trayUsable() {
			checkErr = fmt.Errorf("expected newly created tray to be visible and usable")
			return
		}

		// Simulate AppKit Command-drag removal: AppKit flips NSStatusItem.visible to NO.
		if !setStatusItemVisible(item, false) {
			checkErr = fmt.Errorf("setStatusItemVisible(false) failed")
			return
		}
		if platformTrayVisible(a.tray) || a.trayUsable() {
			checkErr = fmt.Errorf("expected tray to report invisible after removal")
			return
		}
		if a.showMenuBarIcon() {
			checkErr = fmt.Errorf("expected KVO observer to persist showMenuBarIcon=false after removal")
			return
		}

		// Re-enabling via Settings restores visibility immediately.
		a.setShowMenuBarIcon(true)
		if !platformTrayVisible(a.tray) || !a.trayUsable() {
			checkErr = fmt.Errorf("expected tray to become visible again after setShowMenuBarIcon(true)")
			return
		}
		if !a.showMenuBarIcon() {
			checkErr = fmt.Errorf("expected showMenuBarIcon=true after re-enabling")
			return
		}

		// Disabling via Settings hides the icon cleanly without firing a recursive loop.
		a.setShowMenuBarIcon(false)
		if platformTrayVisible(a.tray) || a.trayUsable() {
			checkErr = fmt.Errorf("expected tray to hide after setShowMenuBarIcon(false)")
			return
		}

		// Destroy detaches KVO observer before releasing NSStatusItem.
		a.destroyTray()
		if a.tray != nil || a.trayDetach != nil {
			checkErr = fmt.Errorf("destroyTray did not clear tray/trayDetach")
			return
		}
	})

	if err := mygo.App.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "mygo.App.Run: %v\n", err)
		return 1
	}
	if checkErr != nil {
		fmt.Fprintf(os.Stderr, "tray check failed: %v\n", checkErr)
		return 1
	}
	return 0
}

func TestDarwinTrayObjcAndMygoStruct(t *testing.T) {
	if err := initTrayObjc(); err != nil {
		t.Fatalf("initTrayObjc: %v", err)
	}
	if trayVisibleObserver == 0 {
		t.Fatal("trayVisibleObserver was not initialized")
	}
	if objc.GetClass("NSStatusItem") == 0 {
		t.Fatal("NSStatusItem class not found")
	}
	if got := nativeStatusItem(nil); got != 0 {
		t.Fatalf("nativeStatusItem(nil) = %v, want 0", got)
	}
	field, ok := reflect.TypeOf(mygo.Tray{}).FieldByName("native")
	if !ok || field.Type.Kind() != reflect.Interface {
		t.Fatalf("mygo.Tray.native field changed: ok=%v type=%v", ok, field.Type)
	}
}

func TestDarwinTrayRemovalAllowedLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(os.Environ(), darwinTrayTestEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(msg, "WindowServer") || strings.Contains(msg, "CGS_REQUIRE_INIT") {
			t.Skipf("no macOS GUI WindowServer session: %s", msg)
		}
		t.Fatalf("live darwin tray check failed: %v\noutput:\n%s", err, msg)
	}
}
