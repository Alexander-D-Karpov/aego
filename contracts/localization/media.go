// Package localization exposes the current world's media lookup without owning resources.
package localization

import "aego/core/ids"

const ServiceID = "localization.media"
const PreferenceKind = "localization.preference"

type Media interface {
	Media(base ids.AssetID) ids.AssetID
}
