// Package trybundle validates documentation assets with their runtime codecs.
package trybundle

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/animation/anim"
)

func validateAnimation(artifact asset.TryArtifact, require func(ids.AssetID) error) error {
	if artifact.Kind == asset.ArtAnim {
		clip, err := anim.Unmarshal(artifact.Data)
		if err != nil {
			return err
		}
		for _, id := range clip.Dependencies(ids.AssetID{}) {
			if err := require(id); err != nil {
				return err
			}
		}
		return nil
	}
	graph, err := anim.UnmarshalGraph(artifact.Data)
	if err != nil {
		return err
	}
	for _, state := range graph.States {
		if err := require(state.Clip); err != nil {
			return err
		}
	}
	return nil
}

func Encode(bundle *asset.TryArtifacts) ([]byte, error) {
	return (asset.TryArtifactCodec{Animation: validateAnimation}).Encode(bundle)
}

func Decode(data []byte) (*asset.TryArtifacts, error) {
	return (asset.TryArtifactCodec{Animation: validateAnimation}).Decode(data)
}
