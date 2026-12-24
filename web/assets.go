package web

import (
	"embed"
	"net/http"
)

// Assets contains the dependency-free dashboard shipped by the API binary.
//
//go:embed index.html app.js styles.css
var Assets embed.FS

func Handler() http.Handler { return http.FileServer(http.FS(Assets)) }
