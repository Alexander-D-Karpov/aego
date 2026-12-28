package projectedit

import (
	"strconv"
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/settings"
)

func LayerName(l settings.Layer) string {
	switch l {
	case settings.LayerProject:
		return i18n.Tr("editor.projectsettings.applied_default", "Applied default")
	case settings.LayerUser:
		return i18n.Tr("editor.projectsettings.player_layer", "Player")
	case settings.LayerSession:
		return i18n.Tr("editor.projectsettings.session_layer", "Session")
	}
	return i18n.Tr("editor.projectsettings.tab_defaults", "Defaults")
}

// SettingHint distinguishes applied values from the optional authoring preview.
func SettingHint(st *settings.Store, k settings.Key, preview string) string {
	d := st.Desc(k)
	if d == nil {
		return ""
	}
	lines := []string{LayerName(settings.LayerDefault) + " · " + st.FormatValue(k, d.Default)}
	if preview != "" {
		lines = append(lines, preview)
	}
	if v, ok := st.ProjectValue(k); ok {
		lines = append(lines, LayerName(settings.LayerProject)+" · "+st.FormatValue(k, v))
	}
	if v, ok := st.UserValue(k); ok {
		lines = append(lines, LayerName(settings.LayerUser)+" · "+st.FormatValue(k, v))
	}
	if st.Source(k) == settings.LayerSession {
		lines = append(lines, LayerName(settings.LayerSession)+" · "+st.Format(k))
	}
	if d.HasMin || d.HasMax {
		low, high := "−∞", "∞"
		if d.HasMin {
			low = strconv.FormatFloat(d.Min, 'g', -1, 64)
		}
		if d.HasMax {
			high = strconv.FormatFloat(d.Max, 'g', -1, 64)
		}
		lines = append(lines, strings.TrimSpace(low+" … "+high+" "+d.Unit))
	}
	if hint := st.RestartHint(k, ""); hint != "" {
		lines = append(lines, hint)
	} else if d.Flags.Has(settings.Restart) {
		lines = append(lines, i18n.Tr("editor.projectsettings.restart_needed", "Takes effect on restart"))
	}
	help := d.Help()
	if help != "" {
		lines = append(lines, help)
	}
	if why := st.DisabledReason(k, ""); why != "" && why != help {
		lines = append(lines, why)
	}
	return strings.Join(lines, "\n")
}
