package input

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"strconv"

	"go.akarpov.ru/aego/contracts/inputactions"
)

const commandHeader = "aeinput 3"
const maxTickCommands = 256
const maxCommandBytes = 8 << 20

type commandTrack struct {
	commands     []inputactions.Command
	commandNext  int
	bytes, batch int
	overflow     bool
}

func (t *commandTrack) append(c inputactions.Command) error {
	if c.Tick == 0 || c.Sequence == 0 || c.Owner.IsZero() || c.Placement.IsZero() || c.Document.IsZero() || c.Player < 0 || c.Player >= MaxPlayers || len(c.Action) > 4096 || len(c.Payload) > 65536 || math.IsNaN(float64(c.Value)) || math.IsInf(float64(c.Value), 0) {
		return recErr("invalid command")
	}
	batch := 1
	if n := len(t.commands); n > 0 {
		prev := t.commands[n-1]
		if c.Tick < prev.Tick || c.Sequence <= prev.Sequence {
			return recErr("repeated or out-of-order command")
		}
		if c.Tick == prev.Tick {
			batch = t.batch + 1
		}
	}
	cost := 192 + len(c.Action) + len(c.Payload)
	if batch > maxTickCommands || cost > maxCommandBytes-t.bytes {
		return recErr("command budget exceeded")
	}
	t.bytes += cost
	t.batch = batch
	t.commands = append(t.commands, c)
	return nil
}

func (t *commandTrack) decode(payload string) error {
	if len(payload) > 600<<10 {
		return recErr("command row too long")
	}
	data, err := base64.RawStdEncoding.DecodeString(payload)
	if err != nil {
		return recErr("invalid command row")
	}
	var c inputactions.Command
	if json.Unmarshal(data, &c) != nil {
		return recErr("invalid command payload")
	}
	return t.append(c)
}

func (t *commandTrack) encode(out []byte) []byte {
	for _, c := range t.commands {
		data, err := json.Marshal(c)
		if err != nil {
			return nil
		}
		out = append(out, "c "...)
		out = base64.RawStdEncoding.AppendEncode(out, data)
		out = append(out, '\n')
	}
	return out
}
func (s *Service) RecordCommand(c inputactions.Command) {
	if r := s.rec; r != nil && !r.overflow {
		c.Tick = r.tick
		if r.commandTrack.append(c) != nil {
			r.overflow = true
		}
	}
}

func (s *Service) NextCommand() (inputactions.Command, bool) {
	if p := s.play; p != nil && p.commandNext < len(p.commands) && p.commands[p.commandNext].Tick == p.tick {
		c := p.commands[p.commandNext]
		p.commandNext++
		return c, true
	}
	return inputactions.Command{}, false
}
func (r *Recording) checkCommands() error {
	for i, c := range r.commands {
		if c.Player >= r.players {
			return recErr("invalid player in command " + strconv.Itoa(i+1))
		}
	}
	return nil
}
