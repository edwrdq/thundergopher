//go:build !memdrive

package main

import (
	"gioui.org/app"
	"gioui.org/layout"

	"github.com/edwrdq/thundergopher/native/screens"
)

func startMemDrive(*app.Window, *screens.App) {}

func memFrame(app.FrameEvent) {}

func memFrameLaid(layout.Context) {}

func memFrameDone() {}
