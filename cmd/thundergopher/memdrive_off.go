//go:build !memdrive

package main

import (
	"gioui.org/app"

	"github.com/edwrdq/thundergopher/native/screens"
)

func startMemDrive(*app.Window, *screens.App) {}

func memFrame(app.FrameEvent) {}

func memFrameLaid() {}

func memFrameDone() {}
