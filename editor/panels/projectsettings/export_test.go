package projectsettings

import "go.akarpov.ru/aego/engine/schema"

func (p *Panel) EditDefaultTest(layer, id string, value schema.Value) error {
	p.layer = layer
	if err := p.putDefault(p.d.Settings.Key(id), value); err != nil {
		return err
	}
	p.touch()
	return nil
}

func (p *Panel) Edit(id string, fn func(d any)) {
	if p.work == nil {
		p.reset()
	}
	d := p.draft(id)
	fn(d)
	p.touch()
	p.gesture = false
	p.base = p.capture()
}

func (p *Panel) FocusedField() (string, string, int) {
	return p.page, p.flash, p.tab[p.page]
}

func (p *Panel) Draft(id string) any {
	if p.work == nil {
		p.reset()
	}
	return p.draft(id)
}

func (p *Panel) ApplyTest() string                  { p.apply(); return p.err }
func (p *Panel) FilePathTest() string               { return p.d.Project.FilePath() }
func (p *Panel) EditTitleTest(title string)         { p.work.Window.Title = title; p.touch() }
func (p *Panel) SetReconfigureTest(fn func() error) { p.d.Reconfigure = fn }

func (p *Panel) ReviewTest(f func([]byte, []byte)) error {
	p.d.Compare = f
	return p.review()
}
