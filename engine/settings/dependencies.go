package settings

import "strings"

// ValidateDependencies accepts forward declarations and checks dynamic registrations before startup.
func (s *Store) ValidateDependencies() error {
	aliases := map[string]string{}
	for i := range s.list {
		d := &s.list[i].d
		for _, id := range d.Former {
			if !ValidPath(id) || !strings.HasPrefix(id, d.Owner+".") || s.Key(id) != 0 || aliases[id] != "" {
				return bad(d.ID, "invalid or duplicate former setting "+id)
			}
			aliases[id] = d.ID
		}
	}
	seen := make([]uint8, len(s.list)+1)
	var stack []string
	var visit func(Key) error
	visit = func(k Key) error {
		d := s.Desc(k)
		switch seen[k] {
		case 2:
			return nil
		case 1:
			return bad(d.ID, "dependency cycle "+strings.Join(append(stack, d.ID), " -> "))
		}
		seen[k] = 1
		stack = append(stack, d.ID)
		for _, dep := range d.DependsOn {
			key := s.Key(dep)
			if key == 0 {
				return bad(d.ID, "depends on missing setting "+dep)
			}
			if err := visit(key); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		seen[k] = 2
		return nil
	}
	for k := Key(1); int(k) <= s.Len(); k++ {
		if err := visit(k); err != nil {
			return err
		}
	}
	return nil
}
