package web

import "embed"

//go:embed index.html styles.css app.js modern classic codrops themeforest
var PublicUIFS embed.FS

//go:embed legacy.html
var LegacyIndexHTML []byte

//go:embed desktop/*
var DesktopUIFS embed.FS
