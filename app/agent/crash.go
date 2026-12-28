package agent

import (
	"go.akarpov.ru/aego/project/diagnostics"
	crashsummary "go.akarpov.ru/aego/project/diagnostics/summary"
)

func crashCommands() []*Command {
	return []*Command{
		{Name: "crash.list", Doc: "list anonymous crash summaries for this project", Run: func(s *Session, _ Args) (*Output, error) {
			return &Output{Value: crashsummary.Catalog(s.Project.Root)}, nil
		}},
		{Name: "crash.preview", Doc: "preview the anonymous report and its local archive digest", Args: []Arg{{Name: "id", Type: "string", Pos: true, Required: true, Doc: "report ID from crash.list"}}, Run: func(s *Session, a Args) (*Output, error) {
			r, err := diagnostics.Find(s.Project.Root, a.Str("id"))
			if err != nil {
				return nil, err
			}
			p, err := crashsummary.Preview(r)
			if err != nil {
				return nil, err
			}
			return &Output{Value: p.Review(r.ID)}, nil
		}},
	}
}
