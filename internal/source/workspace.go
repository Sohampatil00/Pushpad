package source

import (
	"fmt"
	"os"
)

type Workspace struct{ Path string }

func NewWorkspace(baseDir string) (Workspace, error) {
	path, err := os.MkdirTemp(baseDir, "pushpad-build-")
	if err != nil {
		return Workspace{}, fmt.Errorf("create build workspace: %w", err)
	}
	return Workspace{Path: path}, nil
}

func (w Workspace) Cleanup() error {
	if w.Path == "" {
		return nil
	}
	return os.RemoveAll(w.Path)
}
