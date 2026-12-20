package web

import "embed"

//go:embed index.html modern classic codrops themeforest
var PublicUIFS embed.FS

//go:embed legacy.html
var LegacyIndexHTML []byte

//go:embed desktop/*
var DesktopUIFS embed.FS
