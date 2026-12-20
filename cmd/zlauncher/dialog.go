package main

import (
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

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
		SetTitle("Importar instância ou modpack").
		CanChooseFiles(true).
		AddFilter("Instância ou modpack (*.zip, *.mrpack)", "*.zip;*.mrpack")
	if d.win != nil {
		dlg.AttachToWindow(d.win)
	}
	return dlg.PromptForSingleSelection()
}

// PickExportMrpack opens a native save dialog for exporting an instance .mrpack.
func (d *DialogService) PickExportMrpack(defaultName string) (string, error) {
	filename := instance.Slug(defaultName) + ".mrpack"
	dlg := d.app.Dialog.SaveFile().
		SetMessage("Exportar modpack").
		SetFilename(filename).
		AddFilter("Modpack (*.mrpack)", "*.mrpack")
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
		SetMessage("Exportar instância").
		SetFilename(filename).
		AddFilter("Instância zlauncher (*.zip)", "*.zip")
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
