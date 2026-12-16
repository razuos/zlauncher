package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func assertEq(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMavenPath(t *testing.T) {
	p, err := MavenPath("net.fabricmc:fabric-loader:0.20.1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertEq(t, p, "net/fabricmc/fabric-loader/0.20.1/fabric-loader-0.20.1.jar")

	p, err = MavenPath("org.lwjgl:lwjgl:3.4.3-mojang:natives-linux")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertEq(t, p, "org/lwjgl/lwjgl/3.4.3-mojang/lwjgl-3.4.3-mojang-natives-linux.jar")

	if _, err := MavenPath("bad:coord"); err == nil {
		t.Fatal("want error")
	}
}

func TestMavenURL(t *testing.T) {
	u, err := MavenURL("https://maven.fabricmc.net", "org.ow2.asm:asm:9.10.1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertEq(t, u, "https://maven.fabricmc.net/org/ow2/asm/asm/9.10.1/asm-9.10.1.jar")

	u, err = MavenURL("https://maven.fabricmc.net/", "org.ow2.asm:asm:9.10.1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertEq(t, u, "https://maven.fabricmc.net/org/ow2/asm/asm/9.10.1/asm-9.10.1.jar")
}

func TestRootPortable(t *testing.T) {
	t.Setenv("ZLAUNCHER_ROOT", "")
	r, err := Root()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	want := filepath.Join(filepath.Dir(exe), "data")
	assertEq(t, r, want)

	tmp := t.TempDir()
	t.Setenv("ZLAUNCHER_ROOT", tmp)
	r, err = Root()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertEq(t, r, tmp)
}

func TestClasspathSep(t *testing.T) {
	want := ":"
	if runtime.GOOS == "windows" {
		want = ";"
	}
	assertEq(t, ClasspathSep(), want)
}
