// Package web 은 바이너리에 넣는 웹 UI 파일이다. 빌드 단계가 없는 HTML, CSS, JavaScript 다.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var files embed.FS

// Static 은 static 폴더를 루트로 하는 파일 시스템이다.
func Static() fs.FS {
	sub, err := fs.Sub(files, "static")
	if err != nil {
		panic(err)
	}
	return sub
}
