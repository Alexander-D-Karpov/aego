package sceneio

import "go.akarpov.ru/aego/format/aetext"

func IsAESC(data []byte) bool { return aetext.IsAESC(data) }

func EncodeAESC(root *aetext.Node) []byte { return aetext.EncodeAESC(root) }

func DecodeAESC(data []byte, name string) (*aetext.Node, error) {
	return aetext.DecodeAESC(data, name)
}
