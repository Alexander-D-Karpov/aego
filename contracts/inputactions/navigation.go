package inputactions

type Navigation uint8

const (
	Cancel Navigation = iota
	Menu
	Previous
	Next
	Left
	Right
	Up
	Down
	Home
	End
	PageUp
	PageDown
	PriorTab
	NextTab
	Decrease
	Increase
	Submit
	Join
	NavigationCount
)

type Signal struct {
	Strength float32
	Pressed  bool
}

var names = [NavigationCount]string{"UICancel", "UIMenu", "UIPrevious", "UINext", "UILeft", "UIRight", "UIUp", "UIDown", "UIHome", "UIEnd", "UIPageUp", "UIPageDown", "UIPriorTab", "UINextTab", "UIDecrease", "UIIncrease", "UISubmit", "UIJoin"}

func (n Navigation) Name() string {
	if n < NavigationCount {
		return names[n]
	}
	return ""
}
