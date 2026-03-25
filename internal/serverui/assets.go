package serverui

import (
	"embed"
	"io/fs"
)

//go:embed dist dist/*
var embedded embed.FS

func Assets() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		return embedded
	}
	return sub
}
