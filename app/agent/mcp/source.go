package mcp

import (
	"errors"
	"sync"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/project"
)

// Source runs the tool catalog: the CLI opens a session per call, the editor runs on its own documents (D341).
type Source interface {
	Run(name string, a agent.Args) (*agent.Output, error)
	Paths() ([]string, error)
	Project() *project.Project
	Rel(p string) (string, error)
}

// Extra is a resource a Source adds to the list, such as the editor's selection.
type Extra struct {
	URI         string
	Name        string
	Description string
	MimeType    string
	Read        func() (string, error)
}

// Tool is a tool the host adds next to the agent commands, such as the editor's ask_user.
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
	ReadOnly    bool
	// Run answers the call; it may block while the user decides.
	Run    func(args map[string]any) (text string, failed bool)
	Output func(map[string]any) (*agent.Output, error)
}

type kitSource struct {
	mu  sync.Mutex
	kit *agent.Kit
}

// Reuse the loaded registry and compiler, but keep the file revision local to each request.
func (k *kitSource) open() (*agent.Session, error) {
	p, err := project.Load(k.kit.Project.Root)
	if err != nil {
		return nil, err
	}
	if p.Module != k.kit.Project.Module || p.Native != k.kit.Project.Native {
		return nil, errors.New("project module changed. Restart MCP to load the new bindings")
	}
	kit := *k.kit
	kit.Project = p
	return kit.Open()
}

func (k *kitSource) Run(name string, a agent.Args) (*agent.Output, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	sess, err := k.open()
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	return agent.Run(sess, name, a)
}

func (k *kitSource) Paths() ([]string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	sess, err := k.open()
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	var out []string
	for _, a := range sess.Pipeline.Assets() {
		out = append(out, a.Path)
	}
	return out, nil
}

func (k *kitSource) Project() *project.Project {
	return k.kit.Project
}

func (k *kitSource) Rel(p string) (string, error) {
	return k.kit.Rel(p)
}
