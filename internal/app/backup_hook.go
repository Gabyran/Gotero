package app

import (
	"context"
	"fmt"
	"log"
	"time"
)

const (
	appBackupInterval = 24 * time.Hour
	appBackupKeep     = 3
)

func (a *App) startBackupCheck() {
	if a == nil {
		return
	}
	a.backupWg.Add(1)
	a.bg(func() {
		defer a.backupWg.Done()
		st := a.currentStore()
		if st == nil {
			return
		}
		if err := st.QuickCheck(context.Background()); err != nil {
			a.logBackupError("startup quick_check", err)
			return
		}
		if _, _, err := st.BackupIfDue(appBackupInterval, appBackupKeep); err != nil {
			a.logBackupError("startup backup", err)
		}
	})
}

func (a *App) waitBackupCheck() {
	if a == nil {
		return
	}
	a.backupWg.Wait()
}

func (a *App) backupOnQuit() {
	if a == nil {
		return
	}
	a.backupWg.Wait()
	st := a.currentStore()
	if st == nil {
		return
	}
	if _, _, err := st.BackupIfDue(appBackupInterval, appBackupKeep); err != nil {
		a.logBackupError("quit backup", err)
	}
}

func (a *App) logBackupError(stage string, err error) {
	if err == nil {
		return
	}
	msg := fmt.Sprintf("sqlite %s: %v", stage, err)
	a.dbg.record(1, msg)
	log.Print(msg)
}
