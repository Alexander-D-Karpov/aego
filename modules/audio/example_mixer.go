//go:build !aego_runtime

package audio

import "go.akarpov.ru/aego/format/aetext"

// ExampleMixer keeps the interactive audio lab and its downloaded project on the same return routes.
func ExampleMixer() *aetext.Node {
	n := &aetext.Node{Head: RoutingID}
	var s MixSettings
	for _, room := range []string{"small", "hall", "tunnel"} {
		s.Children = append(s.Children, ChildBus{ID: room, Parent: "ambience"})
		s.Sends = append(s.Sends, SendRoute{From: "music", To: room, Room: room})
	}
	encodeMixer(&s, n)
	return n
}
