package dialogue

// VisitKeys reports all authored translation keys even for inaccessible or disabled choices.
func (d *Document) VisitKeys(visit func(id, field, key string)) {
	roles, _ := d.source.Field("speakers")
	for _, role := range roles.List {
		var id string
		for _, f := range role.Obj {
			if f.Name == "id" {
				id = f.Value.Str
				break
			}
		}
		visit(id, "name", d.graph.speakers[id].name)
	}
	for i := range d.graph.nodes {
		n := &d.graph.nodes[i]
		if n.kind == "line" {
			visit(n.id, "text", n.text)
			if n.captions != nil {
				for _, c := range n.captions.Cues() {
					visit(n.id, "captions."+c.ID+".key", c.Key)
					if c.Speaker != "" {
						visit(n.id, "captions."+c.ID+".speaker", c.Speaker)
					}
				}
			}
		}
		for j := range n.options {
			o := &n.options[j]
			visit(o.id, "text", o.text)
			if o.reason != "" {
				visit(o.id, "reason", o.reason)
			}
		}
	}
}
