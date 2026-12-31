package asset

import (
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestTextureSourceRolesResolveMetadataNamesAndLinearData(t *testing.T) {
	for _, name := range []string{"hero_n.png", "hero_n.png.meta"} {
		role, err := TextureRoleOf(name, ImportSettings{})
		if err != nil || role != RoleNormal {
			t.Fatalf("%s role=%s err=%v", name, role, err)
		}
	}
	if _, err := TextureSRGB(RoleNormal, ImportSettings{"colorspace": aetext.Ident("srgb")}); err == nil {
		t.Fatal("normal accepted sRGB")
	}
	if linear, err := TextureSRGB(RoleEmissionRGB, ImportSettings{"colorspace": aetext.Ident("linear")}); err != nil || linear {
		t.Fatal("linear emission RGB not represented")
	}
}
