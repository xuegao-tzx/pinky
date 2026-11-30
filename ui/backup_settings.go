package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
)

// Backup runs full setup export/import from Settings › Advanced.
type Backup struct {
	Export         func(dest string) error
	Import         func(src string) error
	ReloadSettings func() Settings
}

func (a *app) settingsBackup(c *mg.Context) {
	if a.opt.Backup == nil {
		return
	}
	p := pal(c)
	mg.Column(c).Gap(sp2).Children(func() {
		mg.Text(c, locales.SettingsBackupTitle()).FontSize(fsBody).FontWeight(fwSemibold)
		mg.Text(c, locales.SettingsBackupDesc()).FontSize(fsSmall).TextColor(p.ink2).LineHeight(1.45)
		mg.Text(c, locales.SettingsBackupWarning()).FontSize(fsSmall).TextColor(p.amber).LineHeight(1.45)
		mg.Row(c).Gap(sp2).Children(func() {
			if button(c, locales.SettingsBackupExport(), btnOpt{}).Clicked() {
				a.startBackupExport()
			}
			if button(c, locales.SettingsBackupImport(), btnOpt{}).Clicked() {
				a.set.backupConfirmImport = true
			}
		})
		if a.set.backupConfirmImport {
			switch mg.AlertDialog(c.Key("backup-import"), &a.set.backupConfirmImport, locales.SettingsBackupConfirmImport(),
				locales.SettingsBackupConfirmImportBody(), locales.SettingsCancel(), locales.SettingsBackupImport()) {
			case 1:
				a.startBackupImport()
			}
		}
	})
}

func (a *app) startBackupExport() {
	if a.set.backupBusy || a.opt.Backup == nil {
		return
	}
	a.set.backupBusy = true
	save := mygo.Dialog.Save
	if a.saveDialog != nil {
		save = a.saveDialog
	}
	name := fmt.Sprintf("OhoPinky-backup-%s.ohopinky.zip", time.Now().Format("20060102-1504"))
	go func() {
		path, err := save(mygo.SaveDialogOptions{
			Title:       locales.SettingsBackupSaveDialog(),
			DefaultPath: name,
		})
		var toast string
		switch {
		case err != nil:
			toast = locales.SettingsBackupFailed(err.Error())
		case path == "":
		default:
			if err := a.opt.Backup.Export(path); err != nil {
				toast = locales.SettingsBackupFailed(err.Error())
			} else {
				toast = locales.SettingsBackupDoneExport()
			}
		}
		a.post(func() {
			a.set.backupBusy = false
			if toast != "" {
				a.toasts = append(a.toasts, toast)
			}
		})
	}()
}

func (a *app) startBackupImport() {
	if a.set.backupBusy || a.opt.Backup == nil {
		return
	}
	a.set.backupBusy = true
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	go func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.SettingsBackupOpenDialog()})
		var toast string
		switch {
		case err != nil:
			toast = locales.SettingsBackupFailed(err.Error())
		case len(paths) == 0:
		default:
			if err := a.opt.Backup.Import(paths[0]); err != nil {
				toast = locales.SettingsBackupFailed(err.Error())
			} else {
				if a.opt.Backup.ReloadSettings != nil {
					a.settings = a.opt.Backup.ReloadSettings()
					a.changed()
				}
				toast = locales.SettingsBackupDoneImport()
			}
		}
		a.post(func() {
			a.set.backupBusy = false
			if toast != "" {
				a.toasts = append(a.toasts, toast)
			}
		})
	}()
}