package editor

import (
	"go.akarpov.ru/aego/engine/i18n"
)

const emptyGraph = `dialogue version=1 {
 entry "Start" id="begin" { name="start" position=[0,0] next={id="exit" to="finish"} }
 end "End" id="finish" { result="done" position=[226,0] }
}
`

const greeting = `dialogue version=1 {
 entry id="begin" { name="start" position=[0,0] next={id="listen" to="voice"} }
 line id="voice" { text="dialogue.greeting" position=[226,0] next={id="leave" to="done"} }
 end id="done" { result="acknowledged" position=[452,0] }
}
`

const gated = `dialogue version=1 {
 variables=[{name="station.power" scope="global" type="bool" default=false}]
 entry id="begin" { name="start" position=[0,110] next={id="check" to="power"} }
 branch id="power" {
  if={var="station.power" op="eq" value=true} position=[226,110]
  next={id="ready" to="answer"} otherwise={id="silent" to="noPower"}
 }
 line id="answer" { text="dialogue.online" position=[452,0] next={id="leave" to="done"} }
 line id="noPower" { text="dialogue.noPower" position=[452,220] next={id="later" to="done"} }
 end id="done" { result="done" position=[678,110] }
}
`

const questOffer = `dialogue version=1 {
 variables=[{name="quest.accepted" scope="global" type="bool" default=false}]
 entry id="start" {name="start" position=[0,80] next={id="enter" to="status"}}
 branch id="status" {
  if={var="quest.accepted" op="eq" value=true} position=[226,80]
  next={id="active" to="resume"} otherwise={id="new" to="offer"}
 }
 line id="resume" {text="quest.progress" position=[452,-96] next={id="continue" to="stay"}}
 line id="offer" {text="quest.offer" position=[452,110] next={id="ask" to="answer"}}
 choice id="answer" {
  position=[678,110] fallback={id="empty" to="leave"}
  option id="yes" {text="quest.accept" next={id="accepted" to="record"}}
  option id="no" {text="quest.decline" next={id="declined" to="leave"}}
 }
 set id="record" {var="quest.accepted" value=true position=[904,0] next={id="saved" to="stay"}}
 end id="stay" {result="active" position=[1130,-60]}
 end id="leave" {result="declined" position=[904,220]}
}
`

const cutscene = `dialogue version=1 {
 entry id="begin" {name="start" position=[0,80] next={id="request" to="play"}}
 action id="play" {
  command="play" argument="intro" position=[226,80]
  next={id="played" to="done"} failed={id="missing" to="failure"}
  ticks=600 timeout={id="expired" to="failure"}
 }
 end id="done" {result="complete" position=[452,0]}
 end id="failure" {result="unavailable" position=[452,172]}
}
`

func presets() ([]string, []string) {
	return []string{
		i18n.Tr("editor.dialogue.empty", "Empty graph"),
		i18n.Tr("editor.dialogue.greeting", "Single line"),
		i18n.Tr("editor.dialogue.answers", "Two replies"),
		i18n.Tr("editor.dialogue.gated", "Conditional dialogue"),
		i18n.Tr("editor.dialogue.offer", "Quest offer"),
		i18n.Tr("editor.dialogue.cinematic", "Play a cutscene"),
	}, []string{emptyGraph, greeting, starter, gated, questOffer, cutscene}
}
