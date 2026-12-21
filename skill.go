// Package codeagentrouter carries the agent skill that ships with the binary.
package codeagentrouter

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed skills/codeagent-router
var skillFS embed.FS

// SkillName is the folder the skill is installed as.
const SkillName = "codeagent-router"

// InstallSkill writes the skill into dir/codeagent-router and returns that
// path. Existing files of the skill are overwritten.
func InstallSkill(dir string) (string, error) {
	root := "skills/" + SkillName
	target := filepath.Join(dir, SkillName)
	err := fs.WalkDir(skillFS, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		dest := filepath.Join(target, rel)
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		data, err := skillFS.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0o644)
	})
	return target, err
}
