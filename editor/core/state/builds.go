package state

import (
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
)

const RecentBuildLimit = 6

// BuildResult is a local recipe for repeating a successful build, never a trusted launch path.
type BuildResult struct {
	Build  project.BuildPreset
	Folder string
}

func (b BuildResult) Valid() bool {
	return b.Build.Check() == nil && len(b.Folder) <= 4096 && (b.Folder == "" || filepath.IsAbs(b.Folder) && !strings.ContainsRune(b.Folder, 0)) && (b.Build.ID == "" && b.Build.Name == "" || project.ValidateBuilds([]project.BuildPreset{b.Build}) == nil)
}

func (s *Editor) writeBuilds(root *aetext.Node) {
	for _, entry := range s.RecentBuilds[:min(len(s.RecentBuilds), RecentBuildLimit)] {
		if !entry.Valid() {
			continue
		}
		n := entry.Build.Node()
		n.Head = "recentBuild"
		n.SetField("folder", aetext.String(entry.Folder))
		root.Blocks = append(root.Blocks, n)
	}
}

func (s *Editor) readBuilds(root *aetext.Node) {
	root.EachBlock("recentBuild", func(n *aetext.Node) {
		if len(s.RecentBuilds) >= RecentBuildLimit {
			return
		}
		folder, ok := n.Field("folder")
		if !ok || folder.Kind != aetext.VString {
			return
		}
		block := n.Clone()
		for i, f := range block.Fields {
			if f.Name == "folder" {
				block.Fields = append(block.Fields[:i], block.Fields[i+1:]...)
				break
			}
		}
		b, err := project.DecodeBuildPreset(block)
		if err != nil {
			return
		}
		r := BuildResult{Build: b, Folder: folder.Str}
		if r.Valid() {
			s.RecentBuilds = append(s.RecentBuilds, r)
		}
	})
}
