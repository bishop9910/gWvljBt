package data

import (
	"os"
	"path/filepath"
	"testing"
)

func touchScanFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestScannerRecognizesStrongEngineAndNestedInstallLayout(t *testing.T) {
	root := t.TempDir()
	touchScanFile(t, filepath.Join(root, "game.exe"))
	touchScanFile(t, filepath.Join(root, "data.xp3"))
	candidate, ok := evaluateDir(root, nil)
	if !ok || candidate.Engine != "KiriKiri" {
		t.Fatalf("strong engine was missed: %+v %v", candidate, ok)
	}

	nested := t.TempDir()
	touchScanFile(t, filepath.Join(nested, "Windows", "launcher.exe"))
	touchScanFile(t, filepath.Join(nested, "Windows", "data.xp3"))
	candidate, ok = evaluateDir(nested, nil)
	if !ok || candidate.Exe == "" || candidate.Engine != "KiriKiri" {
		t.Fatalf("nested install was missed: %+v %v", candidate, ok)
	}
}

func TestScannerUsesFilteredLauncherOnlyWithStrongEngine(t *testing.T) {
	root := t.TempDir()
	touchScanFile(t, filepath.Join(root, "launcher.exe"))
	touchScanFile(t, filepath.Join(root, "scenario.xp3"))
	if candidate, ok := evaluateDir(root, nil); !ok || candidate.Exe == "" {
		t.Fatalf("strong-engine launcher layout was missed: %+v %v", candidate, ok)
	}
}

func TestScannerRejectsGenericUnityAndGameMakerGames(t *testing.T) {
	unity := t.TempDir()
	touchScanFile(t, filepath.Join(unity, "game.exe"))
	touchScanFile(t, filepath.Join(unity, "UnityPlayer.dll"))
	touchScanFile(t, filepath.Join(unity, "game_Data", "resources.assets"))
	touchScanFile(t, filepath.Join(unity, "voice", "voice01.ogg"))
	if candidate, ok := evaluateDir(unity, nil); ok {
		t.Fatalf("generic Unity game became a galgame: %+v", candidate)
	}

	gamemaker := t.TempDir()
	touchScanFile(t, filepath.Join(gamemaker, "game.exe"))
	touchScanFile(t, filepath.Join(gamemaker, "data.win"))
	if candidate, ok := evaluateDir(gamemaker, nil); ok {
		t.Fatalf("generic GameMaker game became a galgame: %+v", candidate)
	}
}

func TestScannerAcceptsUnityVisualNovelStructure(t *testing.T) {
	root := t.TempDir()
	touchScanFile(t, filepath.Join(root, "game.exe"))
	touchScanFile(t, filepath.Join(root, "UnityPlayer.dll"))
	touchScanFile(t, filepath.Join(root, "voice", "voice01.ogg"))
	touchScanFile(t, filepath.Join(root, "scenario", "chapter01.bytes"))
	candidate, ok := evaluateDir(root, nil)
	if !ok || candidate.Engine != "Unity" {
		t.Fatalf("Unity visual novel was missed: %+v %v", candidate, ok)
	}
}

func TestScannerRecognizesNamedEngineExecutables(t *testing.T) {
	tests := []struct{ exe, engine string }{
		{"krkrz.exe", "KiriKiri"}, {"YURIS.exe", "YU-RIS"}, {"BGI.exe", "BGI"},
		{"CatSystem2.exe", "CatSystem2"}, {"CMVS32.exe", "CMVS"}, {"SiglusEngine.exe", "Siglus"},
		{"onscripter-utf8.exe", "ONScripter"}, {"rlvm.exe", "RealLive"}, {"ArtemisEngine.exe", "Artemis"},
		{"Majiro.exe", "Majiro"},
	}
	for _, test := range tests {
		t.Run(test.exe, func(t *testing.T) {
			root := t.TempDir()
			touchScanFile(t, filepath.Join(root, test.exe))
			candidate, ok := evaluateDir(root, nil)
			if !ok || candidate.Engine != test.engine {
				t.Fatalf("%s was not recognized: %+v %v", test.exe, candidate, ok)
			}
		})
	}
}

func TestScannerRecognizesAdditionalPackAndScriptFingerprints(t *testing.T) {
	tests := []struct{ file, engine string }{
		{"archive.sar", "NScripter"}, {"script.rpyc", "Ren'Py"}, {"scenario.mjo", "Majiro"},
		{"data.cst", "Artemis"}, {"Game.rgss3a", "RPG Maker"}, {"Data.wolf", "Wolf RPG"},
	}
	for _, test := range tests {
		t.Run(test.file, func(t *testing.T) {
			root := t.TempDir()
			touchScanFile(t, filepath.Join(root, "game.exe"))
			touchScanFile(t, filepath.Join(root, test.file))
			candidate, ok := evaluateDir(root, nil)
			if test.engine == "RPG Maker" || test.engine == "Wolf RPG" {
				// These engines are weak because the same containers are common in non-VN games.
				if ok {
					t.Fatalf("weak %s fingerprint became a candidate without VN structure: %+v", test.engine, candidate)
				}
				return
			}
			if !ok || candidate.Engine != test.engine {
				t.Fatalf("%s was not recognized: %+v %v", test.file, candidate, ok)
			}
		})
	}
}
