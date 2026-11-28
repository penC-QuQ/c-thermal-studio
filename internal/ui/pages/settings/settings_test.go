package settings

import (
	"testing"

	"c-thermal-studio/internal/protocol"
)

func baseSettings() protocol.Settings {
	return protocol.Settings{
		Style:      protocol.StyleIron,
		FPS:        protocol.FPS8,
		Language:   protocol.LanguageZH,
		Emissivity: 0.95,
		Backlight:  500,
	}
}

func basePage() *Page {
	return &Page{
		style:      styleLabels[0],
		fps:        fpsLabels[4],
		language:   0,
		emissivity: 0.95,
		backlight:  500,
	}
}

func TestBuildPatchScaleAlgorithm(t *testing.T) {
	settings := baseSettings()
	settings.HasScaleAlgorithm = true
	settings.ScaleAlgorithm = protocol.ScaleBilinearFast
	page := basePage()
	page.scale = int(protocol.ScaleNearestNeighbor)

	patch, changed := page.buildPatch(settings)
	if !changed {
		t.Fatal("插值方式变化应标记为已修改")
	}
	if patch.ScaleAlgorithm == nil || *patch.ScaleAlgorithm != protocol.ScaleNearestNeighbor {
		t.Fatalf("插值方式补丁 = %v，期望 nearest", patch.ScaleAlgorithm)
	}
}

func TestBuildPatchScaleAlgorithmUnsupported(t *testing.T) {
	settings := baseSettings()
	settings.HasScaleAlgorithm = false
	page := basePage()
	page.scale = int(protocol.ScaleNearestNeighbor)

	patch, changed := page.buildPatch(settings)
	if changed || patch.ScaleAlgorithm != nil {
		t.Fatalf("旧固件不应下发插值方式: changed=%v patch=%+v", changed, patch)
	}
}
