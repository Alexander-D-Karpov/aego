package sdk

import (
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
)

type (
	SectionDesc[T any] = module.SectionDesc[T]
	SectionMove        = module.SectionMove
	Sections           = module.Sections
	Diagnostic         = problems.Diagnostic
	ProblemSource      = problems.Source
	ProblemService     = problems.Service
	Subject            = problems.Subject
	AddContext         = module.AddContext
	ValidateContext    = module.ValidateContext
	ChangeSet          = module.ChangeSet
	Change             = module.Change
)

const (
	SeverityInfo    = problems.Info
	SeverityWarning = problems.Warning
	SeverityError   = problems.Error
)

func ProjectSection[T any](r *Registry, d SectionDesc[T]) {
	r.r.ProjectSection(d)
}

func Section[T any](ctx *InitContext, id string) (*T, bool) {
	return module.SectionValue[T](ctx.Sections, id)
}

func Diagnostics(ctx *InitContext) *ProblemService {
	return ctx.Problems
}

type (
	SettingDesc       = es.Desc
	SettingKind       = schema.Kind
	SettingValue      = schema.Value
	SettingsBlock     = es.MigrationBlock
	SettingsMigration = es.Migration
	SettingKey        = es.Key
	SettingChoice     = es.Choice
	SettingsStore     = es.Store
)

const (
	SettingBool   = schema.KindBool
	SettingInt    = schema.KindInt64
	SettingFloat  = schema.KindFloat64
	SettingEnum   = schema.KindEnum
	SettingString = schema.KindString
	SettingList   = schema.KindList
	SettingVec2   = schema.KindVec2
	SettingColor  = schema.KindColor

	SettingUser          = es.User
	SettingProject       = es.Project
	SettingRestart       = es.Restart
	SettingTransient     = es.Transient
	SettingAccessibility = es.Accessibility
	SettingConfirm       = es.Confirm
	SettingPortable      = es.Portable
)

func SettingBoolValue(v bool) SettingValue      { return schema.Bool(v) }
func SettingIntValue(v int64) SettingValue      { return schema.Int64(v) }
func SettingFloatValue(v float64) SettingValue  { return schema.Float64(v) }
func SettingEnumValue(v int64) SettingValue     { return schema.Enum(v) }
func SettingStringValue(v string) SettingValue  { return schema.String(v) }
func SettingListValue(v ...string) SettingValue { return es.Strings(v...) }
func SettingVec2Value(v Vec2) SettingValue      { return schema.Vec2(v) }
func SettingColorValue(v Color) SettingValue    { return schema.Color(v) }

func Setting(r *Registry, d SettingDesc) {
	r.r.Setting(d)
}

// SettingsVersion registers one migration for this module’s project defaults and user preferences.
func SettingsVersion(r *Registry, version int, migrate SettingsMigration) {
	r.r.SettingsVersion(version, migrate)
}

func Settings(ctx *Context) *SettingsStore {
	s, _ := engine.Service[*es.Store](ctx.Engine, es.ServiceID)
	return s
}
