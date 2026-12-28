package integration

import (
	"bytes"
	"testing"
	"time"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/docs"
	"go.akarpov.ru/aego/editor/panels/projectsettings"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/platform/input"
)

func TestCodeSettingDefinition(t *testing.T) {
	defer i18n.Default().SetLanguage(i18n.Default().Language())
	const path = "scripts/radio/receiver.aes"
	const id = "narrative.rate"
	for _, lang := range []string{"ru", "en"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv("AEGO_LANG", lang)
			s, _, _, _ := setupCodeFixture(t, "last-signal", path, path)
			w := s.App.Workspace()
			panel, ok := w.Panel(projectsettings.ID)
			if !ok {
				t.Fatal("missing settings panel")
			}
			settings := panel.(*projectsettings.Panel)
			doc := s.App.Context().Docs.Script(path)
			off := bytes.Index(doc.Code.Bytes(), []byte(id))
			if off < 0 {
				t.Fatal("missing dialogue rate")
			}

			rev := s.Project.Revision()
			for _, scan := range []input.Scancode{input.KeyF12, input.KeyF1} {
				s.App.Context().Open(context.AtOffset(path, off+4))
				deadline := time.Now().Add(10 * time.Second)
				for {
					s.Step()
					if _, rev := s.App.Context().Code.LiveProblems(); rev != 0 {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("code analysis did not finish")
					}
				}
				s.Step()
				push(t, s, key(scan, 0)...)
				s.Step()
				if scan == input.KeyF12 {
					if !w.Visible(projectsettings.ID) || settings.HelpKey() != id {
						t.Fatalf("settings not focused on %q, got %q, focused=%s at %d/%d", id, settings.HelpKey(), w.Focused(), doc.Code.Cursor(), off+4)
					}
					continue
				}
				help, ok := w.Panel(docs.ID)
				if !ok || !w.Visible(docs.ID) || help.(*docs.Panel).Current() != "setting/"+id {
					t.Fatal("setting reference not opened", w.Visible(docs.ID), w.Focused())
				}
			}
			ctx := s.App.Context()
			remove := ctx.Problems.Add(problems.Source{Revision: func() uint64 { return 1 }, Append: func(rows []problems.Diagnostic) []problems.Diagnostic {
				return append(rows, problems.Diagnostic{Owner: "settings", Code: "CFG003", Severity: problems.Error, Message: "test limit", Subject: problems.Subject{Kind: problems.SubjectSetting, Setting: "display.frameLimit"}})
			}})
			defer remove()
			rows, _ := ctx.ScriptProblems(nil)
			for _, pr := range rows {
				if pr.Setting == "display.frameLimit" {
					ctx.Open(pr.Location())
					break
				}
			}
			s.Step()
			if !w.Visible(projectsettings.ID) || settings.HelpKey() != "display.frameLimit" {
				t.Fatalf("failed to follow a setting problem: %q", settings.HelpKey())
			}
			if rev != s.Project.Revision() || doc.Code.Cursor() != off+4 {
				t.Fatal("navigation changed project or script cursor")
			}
		})
	}
}
