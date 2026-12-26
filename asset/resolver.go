package asset

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/render/material"
	"go.akarpov.ru/aego/render/mesh"
	"go.akarpov.ru/aego/render/texture"
)

const CodeGameDocument = "GUI001"
const CodeDialogue = "DLG001"
const CodeVideo = "VID001"
const CodeRecording = "VID002"
const CodeSequence = "SEQ001"

type ArtifactKind string

const (
	ArtTexture       ArtifactKind = "texture"
	ArtAtlasPage     ArtifactKind = "atlaspage"
	ArtSpriteRegion  ArtifactKind = "spriteregion"
	ArtScene         ArtifactKind = "scene"
	ArtPrefab        ArtifactKind = "prefab"
	ArtMesh          ArtifactKind = "mesh"
	ArtScript        ArtifactKind = "script"
	ArtData          ArtifactKind = "data"
	ArtTable         ArtifactKind = "table"
	ArtPreset        ArtifactKind = "preset"
	ArtAudio         ArtifactKind = "audio"
	ArtAnim          ArtifactKind = "anim"
	ArtCtrl          ArtifactKind = "animctrl"
	ArtShader        ArtifactKind = "shader"
	ArtShaderInclude ArtifactKind = "shaderinclude"
	ArtMaterial      ArtifactKind = "material"
	ArtTileSet       ArtifactKind = "tileset"
	ArtLocales       ArtifactKind = "locales"
	ArtDialogue      ArtifactKind = "dialogue"
	ArtSequence      ArtifactKind = "sequence"
	ArtVideo         ArtifactKind = "video"
	ArtVideoPoster   ArtifactKind = "videoposter"
	ArtVideoPage     ArtifactKind = "videopage"
	ArtUIDocument    ArtifactKind = "uidoc"
	ArtFont          ArtifactKind = "font"
	ArtStamp         ArtifactKind = "stamp"
)

type Reloaded struct {
	ID   ids.AssetID
	Kind ArtifactKind
}

type Resolver interface {
	Texture(id ids.AssetID) (texture.Region, bool)
	Mesh(id ids.AssetID) (*mesh.Mesh, bool)
	Scene(id ids.AssetID) ([]byte, bool)
	Prefab(id ids.AssetID) ([]byte, bool)
	Generation() uint32
	Subscribe(fn func(Reloaded)) func()
}

type Decoder interface {
	Decoded(id ids.AssetID, key string, build func() (any, error)) (any, error)
}

type AnimSource interface {
	Anim(id ids.AssetID) ([]byte, bool)
}

type CtrlSource interface {
	Controller(id ids.AssetID) ([]byte, bool)
}

type PresetSource interface {
	Preset(ids.AssetID) ([]byte, bool)
}

type DataSource interface {
	Data(id ids.AssetID) ([]byte, bool)
	Table(id ids.AssetID) ([]byte, bool)
}

// MaterialSource is optional so resolvers for scenes without materials remain valid. Runtime loaders expose only prepared definitions through this API.
type MaterialSource interface {
	Material(id ids.AssetID) (*material.Material, bool)
}

type ShaderSource interface {
	Shader(id ids.AssetID) (*material.Shader, bool)
}

// NormalSource optionally associates a prepared asset; an unresolved saved normal reference retains its nonzero ID.
type NormalSource interface {
	NormalFor(albedo ids.AssetID) (normalID ids.AssetID, region texture.Region, ok bool)
}

// TextureMetadata describes prepared source semantics without a GPU, letting validators and export distinguish valid data masks from unresolved references.
type TextureMetadata struct {
	Width, Height int
	Semantic      TextureSemantic
	Region        bool
}

type TextureMetadataSource interface {
	TextureMetadata(ids.AssetID) (TextureMetadata, bool)
}

// EmissionSource exposes prepared independent region mappings.
type EmissionSource interface {
	EmissionFor(albedo ids.AssetID) (ids.AssetID, texture.Emission, bool)
}

type TileSetSource interface {
	TileSet(id ids.AssetID) ([]byte, bool)
}

// SceneReadSource captures an indexed, prepared artifact on the owner thread.
type SceneReadSource interface {
	PrepareSceneRead(ids.AssetID) (func() ([]byte, error), error)
}
