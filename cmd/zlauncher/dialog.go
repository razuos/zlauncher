package main

import (
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"zlauncher/internal/i18n"
	"zlauncher/internal/instance"
)

// DialogService exposes native file open/save dialogs to the frontend.
type DialogService struct {
	app *application.App
	win *application.WebviewWindow
}

// PickImportZip opens a native file picker for importing an instance .zip.
func (d *DialogService) PickImportZip() (string, error) {
	dlg := d.app.Dialog.OpenFile().
		SetTitle(i18n.T("Importar instância ou modpack")).
		CanChooseFiles(true).
		AddFilter(i18n.T("Instância ou modpack (*.zip, *.mrpack)"), "*.zip;*.mrpack")
	if d.win != nil {
		dlg.AttachToWindow(d.win)
	}
	return dlg.PromptForSingleSelection()
}

// PickExportMrpack opens a native save dialog for exporting an instance .mrpack.
func (d *DialogService) PickExportMrpack(defaultName string) (string, error) {
	filename := instance.Slug(defaultName) + ".mrpack"
	dlg := d.app.Dialog.SaveFile().
		SetMessage(i18n.T("Exportar modpack")).
		SetFilename(filename).
		AddFilter(i18n.T("Modpack (*.mrpack)"), "*.mrpack")
	if d.win != nil {
		dlg.AttachToWindow(d.win)
	}
	dest, err := dlg.PromptForSingleSelection()
	if err != nil || dest == "" {
		return dest, err
	}
	if !strings.HasSuffix(strings.ToLower(dest), ".mrpack") {
		dest += ".mrpack"
	}
	return dest, nil
}

// PickExportZip opens a native save dialog for exporting an instance .zip.
func (d *DialogService) PickExportZip(defaultName string) (string, error) {
	filename := instance.Slug(defaultName) + ".zip"
	dlg := d.app.Dialog.SaveFile().
		SetMessage(i18n.T("Exportar instância")).
		SetFilename(filename).
		AddFilter(i18n.T("Instância zlauncher (*.zip)"), "*.zip")
	if d.win != nil {
		dlg.AttachToWindow(d.win)
	}
	dest, err := dlg.PromptForSingleSelection()
	if err != nil || dest == "" {
		return dest, err
	}
	if !strings.HasSuffix(strings.ToLower(dest), ".zip") {
		dest += ".zip"
	}
	return dest, nil
}
