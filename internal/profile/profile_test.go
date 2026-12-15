package profile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zlauncher/internal/meta"
)

func loadFixture(t *testing.T, name string) *meta.VersionJSON {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	v, err := meta.ParseVersion(b)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return v
}

func TestAllowed(t *testing.T) {
	tests := []struct {
		name  string
		rules []meta.Rule
		env   Env
		want  bool
	}{
		{
			name:  "nil rules",
			rules: nil,
			env:   Env{OS: "linux"},
			want:  true,
		},
		{
			name:  "allow os linux on linux",
			rules: []meta.Rule{{Action: "allow", OS: &meta.OSRule{Name: "linux"}}},
			env:   Env{OS: "linux"},
			want:  true,
		},
		{
			name:  "allow os linux on windows",
			rules: []meta.Rule{{Action: "allow", OS: &meta.OSRule{Name: "linux"}}},
			env:   Env{OS: "windows"},
			want:  false,
		},
		{
			name: "last match wins disallow windows",
			rules: []meta.Rule{
				{Action: "allow"},
				{Action: "disallow", OS: &meta.OSRule{Name: "windows"}},
			},
			env:  Env{OS: "windows"},
			want: false,
		},
		{
			name:  "feature required when empty",
			rules: []meta.Rule{{Action: "allow", Features: map[string]bool{"is_demo_user": true}}},
			env:   Env{OS: "linux"},
			want:  false,
		},
		{
			name:  "arch x86 never matches",
			rules: []meta.Rule{{Action: "allow", OS: &meta.OSRule{Arch: "x86"}}},
			env:   Env{OS: "windows"},
			want:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Allowed(tc.rules, tc.env); got != tc.want {
				t.Errorf("Allowed() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestResolveVanilla264Linux(t *testing.T) {
	v := loadFixture(t, "mojang-26.4.json")
	r, err := Resolve(v, nil, Env{OS: "linux"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if r.ID != "26.4" {
		t.Errorf("ID = %q, want 26.4", r.ID)
	}
	if r.MainClass != "net.minecraft.client.main.Main" {
		t.Errorf("MainClass = %q, want net.minecraft.client.main.Main", r.MainClass)
	}
	if r.JavaMajor != 25 {
		t.Errorf("JavaMajor = %d, want 25", r.JavaMajor)
	}
	if r.JavaComponent != "java-runtime-epsilon" {
		t.Errorf("JavaComponent = %q, want java-runtime-epsilon", r.JavaComponent)
	}

	var hasLinuxLWJGL bool
	for _, lib := range r.Libraries {
		if lib.Key == "org.lwjgl:lwjgl:natives-linux" {
			hasLinuxLWJGL = true
		}
		if strings.Contains(lib.Key, "natives-windows") {
			t.Errorf("unexpected windows native lib: %s", lib.Key)
		}
		if strings.Contains(lib.Key, "natives-macos") {
			t.Errorf("unexpected macos native lib: %s", lib.Key)
		}
		if strings.HasSuffix(lib.Key, "-arm64") {
			t.Errorf("unexpected arm64 lib: %s", lib.Key)
		}
	}
	if !hasLinuxLWJGL {
		t.Errorf("missing org.lwjgl:lwjgl:natives-linux")
	}

	if slices.Contains(r.GameArgs, "--demo") {
		t.Errorf("GameArgs should not contain --demo")
	}
	if slices.Contains(r.GameArgs, "--quickPlayPath") {
		t.Errorf("GameArgs should not contain --quickPlayPath")
	}
	if slices.Contains(r.JVMArgs, "-XstartOnFirstThread") {
		t.Errorf("JVMArgs should not contain -XstartOnFirstThread")
	}
}

func TestResolveVanilla264Windows(t *testing.T) {
	v := loadFixture(t, "mojang-26.4.json")
	r, err := Resolve(v, nil, Env{OS: "windows"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	var hasWinLWJGL bool
	for _, lib := range r.Libraries {
		if lib.Key == "org.lwjgl:lwjgl:natives-windows" {
			hasWinLWJGL = true
		}
		if strings.Contains(lib.Key, "natives-windows-arm64") {
			t.Errorf("unexpected windows arm64 native lib: %s", lib.Key)
		}
	}
	if !hasWinLWJGL {
		t.Errorf("missing org.lwjgl:lwjgl:natives-windows")
	}

	var hasHeapDump bool
	for _, arg := range r.JVMArgs {
		if strings.Contains(arg, "HeapDumpPath") {
			hasHeapDump = true
			break
		}
	}
	if !hasHeapDump {
		t.Errorf("JVMArgs missing HeapDumpPath arg: %v", r.JVMArgs)
	}
}

func TestResolveFabric(t *testing.T) {
	vanilla := loadFixture(t, "mojang-26.4.json")
	fabric := loadFixture(t, "fabric-0.20.1-26.4.json")

	r, err := Resolve(vanilla, fabric, Env{OS: "linux"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if r.ID != "fabric-loader-0.20.1-26.4" {
		t.Errorf("ID = %q, want fabric-loader-0.20.1-26.4", r.ID)
	}
	if r.MainClass != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Errorf("MainClass = %q, want net.fabricmc.loader.impl.launch.knot.KnotClient", r.MainClass)
	}
	if len(r.Libraries) == 0 || r.Libraries[0].Key != "org.ow2.asm:asm" {
		t.Fatalf("Libraries[0] = %+v, want Key org.ow2.asm:asm", r.Libraries[0])
	}

	seen := make(map[string]bool)
	var fabricLoaderLib, asmLib *Lib
	for i := range r.Libraries {
		lib := &r.Libraries[i]
		if seen[lib.Key] {
			t.Errorf("duplicate library key: %s", lib.Key)
		}
		seen[lib.Key] = true
		switch lib.Key {
		case "net.fabricmc:fabric-loader":
			fabricLoaderLib = lib
		case "org.ow2.asm:asm":
			asmLib = lib
		}
	}

	const wantEmu = "-DFabricMcEmu= net.minecraft.client.main.Main "
	if !slices.Contains(r.JVMArgs, wantEmu) {
		t.Errorf("JVMArgs missing %q: %v", wantEmu, r.JVMArgs)
	}

	if fabricLoaderLib == nil {
		t.Fatal("missing net.fabricmc:fabric-loader")
	}
	const wantLoaderURL = "https://maven.fabricmc.net/net/fabricmc/fabric-loader/0.20.1/fabric-loader-0.20.1.jar"
	if fabricLoaderLib.URL != wantLoaderURL {
		t.Errorf("fabric-loader URL = %q, want %q", fabricLoaderLib.URL, wantLoaderURL)
	}
	if fabricLoaderLib.SHA1 != "" {
		t.Errorf("fabric-loader SHA1 = %q, want empty", fabricLoaderLib.SHA1)
	}

	if asmLib == nil {
		t.Fatal("missing org.ow2.asm:asm")
	}
	const wantAsmSHA1 = "ada2141c0cc52ee8f5c48cd5fa4ce0e794f22236"
	if asmLib.SHA1 != wantAsmSHA1 {
		t.Errorf("org.ow2.asm:asm SHA1 = %q, want %q", asmLib.SHA1, wantAsmSHA1)
	}
}

func TestResolveInheritsMismatch(t *testing.T) {
	vanilla := loadFixture(t, "mojang-26.4.json")
	fabric := loadFixture(t, "fabric-0.20.1-26.4.json")
	fabric.InheritsFrom = "26.1"

	if _, err := Resolve(vanilla, fabric, Env{OS: "linux"}); err == nil {
		t.Fatal("Resolve() = nil error, want error for inheritsFrom mismatch")
	}
}
