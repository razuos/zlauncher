# zlauncher MVP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Launcher de Minecraft Java (Linux/Windows x64) com instâncias, Vanilla/Fabric/Quilt, modo offline, Java gerenciado e export/import zip.

**Architecture:** Core em Go puro em `internal/*`, testável sem UI, exercitado primeiro por um CLI de desenvolvimento (`cmd/zl-cli`). Depois uma fachada (`internal/app`) é exposta a uma UI Wails v3 + Svelte 5 em `cmd/zlauncher` + `frontend/`.

**Tech Stack:** Go 1.25 (instalado: go1.25.5), stdlib, `golang.org/x/sync/errgroup`, `golang.org/x/text/unicode/norm`, Wails v3 (v3.1.0), Svelte 5 + Vite.

**Spec:** `docs/superpowers/specs/2026-12-15-zlauncher-design.md`. Leia o spec antes de cada tarefa. A seção citada em cada tarefa é a fonte dos valores exatos.

## Global Constraints

- Módulo Go: `zlauncher`. `go.mod` com `go 1.25`.
- Plataformas: só `linux/amd64` e `windows/amd64`. Código específico de OS via `runtime.GOOS` ou arquivos `_windows.go`/`_linux.go`.
- Dependências permitidas: stdlib, `golang.org/x/sync`, `golang.org/x/text`, `github.com/wailsapp/wails/v3`. Nenhuma outra sem justificar no commit.
- Pacotes em `internal/` não importam Wails. Só `internal/app` e `cmd/zlauncher` importam.
- Toda escrita de JSON de estado (instance.json, settings.json, cache) é atômica: temp no mesmo diretório + `os.Rename` (spec §6).
- Toda URL base de rede é campo de struct (não constante solta), para os testes apontarem para `httptest`.
- Testes não acessam a internet. Usam `testdata/` e `httptest`.
- Mensagens para o usuário em PT-BR, sem jargão (spec §9). Detalhes técnicos vão para o log.
- Commits pequenos, mensagem Conventional Commits, terminando com a linha `Co-Authored-By` que o executor usar.
- `go vet ./...` e `go test ./...` passando ao fim de cada tarefa.

## Review Focus

1. **Zip malicioso ou estranho no import** (`../`, caminho absoluto, `C:\`, symlink, zip enorme): deve ser rejeitado sem escrever nada fora do diretório destino. Teste na Task 8.
2. **Downloads interrompidos/corrompidos** (`.part` sobrando, sha1 errado, servidor devolvendo 500 e depois 200): o próximo `prepare` termina com arquivos corretos. Teste na Task 3.
3. **Nome de instância com acento, emoji ou só símbolos** ("Café ☕", "???"): o slug é válido no Windows e no Linux e nunca vazio. Teste na Task 7.
4. **Caminhos com espaço** (usuário Windows `C:\Users\João Silva\AppData\...`): cada arg é um elemento do slice, nunca concatenado ou dividido por espaço. Teste na Task 6.
5. **Rede caída com cache presente**: lista de versões e lançamento funcionam a partir do cache. Teste na Task 4.

---

### Task 1: Scaffold, paths e coordenadas maven

**Files:**
- Create: `go.mod`, `internal/paths/paths.go`, `internal/paths/paths_test.go`, `.gitignore` (`/build/`, `/frontend/node_modules/`, `/frontend/dist/`, `*.part`)

**Interfaces:**
- Produces:
  - `paths.Root() (string, error)`: raiz de dados (spec §6). Linux: `$XDG_DATA_HOME/zlauncher` ou `~/.local/share/zlauncher`. Windows: `%APPDATA%\zlauncher`.
  - `paths.MavenPath(coord string) (string, error)`: `"group:artifact:version[:classifier]"` → caminho relativo com `/` (spec §7.4). Erro se tiver menos de 3 partes.
  - `paths.MavenURL(base, coord string) (string, error)`: base com `/` final garantido + MavenPath.
  - `paths.ClasspathSep() string`: `";"` no Windows, `":"` no Linux.

- [ ] **Step 1: Testes**
```go
func TestMavenPath(t *testing.T) {
    p, _ := MavenPath("net.fabricmc:fabric-loader:0.20.1")
    assertEq(t, p, "net/fabricmc/fabric-loader/0.20.1/fabric-loader-0.20.1.jar")
    p, _ = MavenPath("org.lwjgl:lwjgl:3.4.3-mojang:natives-linux")
    assertEq(t, p, "org/lwjgl/lwjgl/3.4.3-mojang/lwjgl-3.4.3-mojang-natives-linux.jar")
    if _, err := MavenPath("bad:coord"); err == nil { t.Fatal("want error") }
}
func TestMavenURL(t *testing.T) {
    u, _ := MavenURL("https://maven.fabricmc.net", "org.ow2.asm:asm:9.10.1")
    assertEq(t, u, "https://maven.fabricmc.net/org/ow2/asm/asm/9.10.1/asm-9.10.1.jar")
}
func TestRootLinuxXDG(t *testing.T) { // skip se GOOS != linux
    t.Setenv("XDG_DATA_HOME", "/tmp/xdg"); r, _ := Root(); assertEq(t, r, "/tmp/xdg/zlauncher")
}
```
- [ ] **Step 2:** `go test ./internal/paths/` → FAIL (não compila).
- [ ] **Step 3:** Implementar `go.mod` (`module zlauncher`, `go 1.25`) e `internal/paths/paths.go`.
- [ ] **Step 4:** `go test ./internal/paths/ && GOOS=windows go vet ./internal/paths/` → PASS.
- [ ] **Step 5:** Commit `chore: scaffold module and paths helpers`.

---

### Task 2: Tipos de metadados e resolução de perfil

**Files:**
- Create: `internal/meta/types.go`, `internal/meta/types_test.go`, `internal/profile/rules.go`, `internal/profile/resolve.go`, `internal/profile/profile_test.go`
- Uses: `testdata/mojang-26.4.json`, `testdata/fabric-0.20.1-26.4.json`, `testdata/quilt-0.30.2-26.1.json`

**Interfaces:**
- Consumes: `paths.MavenPath`, `paths.MavenURL`.
- Produces (`internal/meta`):
```go
type Rule struct {
    Action   string            `json:"action"`
    OS       *struct{ Name, Arch, Version string } `json:"os,omitempty"`
    Features map[string]bool   `json:"features,omitempty"`
}
type Artifact struct { Path, SHA1, URL string; Size int64 } // tags json: path, sha1, url, size
type Library struct {
    Name      string `json:"name"`
    URL       string `json:"url,omitempty"`      // maven base (Fabric/Quilt)
    SHA1      string `json:"sha1,omitempty"`     // Fabric
    Size      int64  `json:"size,omitempty"`
    Downloads *struct{ Artifact *Artifact `json:"artifact"` } `json:"downloads,omitempty"` // Mojang
    Rules     []Rule `json:"rules,omitempty"`
}
// Argument: no JSON é string OU {rules, value}, e value é string OU []string.
type Argument struct { Rules []Rule; Values []string } // UnmarshalJSON custom
type Arguments struct { Game, JVM []Argument }        // json: game, jvm
type VersionJSON struct {
    ID, MainClass, Type, InheritsFrom string // json: id, mainClass, type, inheritsFrom
    JavaVersion struct{ Component string; MajorVersion int } // json: javaVersion{component, majorVersion}
    AssetIndex struct{ ID, SHA1, URL string; Size, TotalSize int64 }
    Downloads struct{ Client Artifact }       // json: downloads.client
    Libraries []Library
    Arguments Arguments
}
func ParseVersion(b []byte) (*VersionJSON, error) // serve para Mojang e perfis de loader
```
- Produces (`internal/profile`):
```go
type Env struct { OS string; Features map[string]bool } // OS: "linux"|"windows"
func Allowed(rules []meta.Rule, env Env) bool
type Lib struct { Key string; Path string; URL string; SHA1 string; Size int64 } // Path relativo a <root>/libraries
type Resolved struct {
    ID, MainClass string
    MCVersion string
    Libraries []Lib
    JVMArgs, GameArgs []string // já expandidos pelas rules, ainda COM placeholders
    JavaComponent string; JavaMajor int
    AssetIndex  meta.VersionJSON.AssetIndex-equivalente (reusar o tipo nomeado em meta: declare `type AssetIndex struct{...}` em meta)
    Client meta.Artifact
}
func Resolve(vanilla *meta.VersionJSON, loader *meta.VersionJSON /* nil = vanilla */, env Env) (*Resolved, error)
```
Nota: em `meta`, declare `AssetIndex` e `JavaVersion` como tipos nomeados, e use esses mesmos tipos em `Resolved`.

Regras do Resolve (spec §7.5, §7.6):
- Rules: sem rules = permitido; com rules = começa negado, a última que casa vence. `os.name` compara com `env.OS` (`osx` nunca casa). `os.arch == "x86"` nunca casa. `os.version` é ignorado. `features` casa se cada chave tem o valor esperado em `env.Features` (ausente = false).
- Filtro extra: descartar libs cujo classifier (4ª parte de `name`) termina em `-arm64`, `-arm32` ou `-x86`.
- Lib Mojang: Path/URL/SHA1/Size vêm de `downloads.artifact`. Lib de loader: Path=`MavenPath(name)`, URL=`MavenURL(url,name)`, SHA1/Size se existirem.
- Key = `group:artifact` + (`:classifier` se houver). Ordem: libs do loader, depois vanilla. Dedupe por Key, a primeira vence.
- Se o loader tiver `inheritsFrom != vanilla.ID`: erro.
- ID = loader.ID se houver loader, senão vanilla.ID. MainClass = loader.MainClass se não vazio.
- JVMArgs = vanilla.jvm ++ loader.jvm. GameArgs = vanilla.game ++ loader.game. Cada string fica intacta (não dividir por espaço).

- [ ] **Step 1: Testes**
```go
func TestParseArgumentForms(t *testing.T) // string, {rules,value:string}, {rules,value:[]} → Values corretos
func TestAllowed(t *testing.T) // tabela:
//  nil rules → true
//  [{allow os linux}] env linux → true; env windows → false
//  [{allow},{disallow os windows}] env windows → false (last wins)
//  [{allow features{is_demo_user:true}}] Features vazio → false
//  [{allow os{arch:x86}}] → false
func TestResolveVanilla264Linux(t *testing.T) {
    // ParseVersion(testdata/mojang-26.4.json); Resolve(v, nil, Env{OS:"linux"})
    // ID=="26.4", MainClass=="net.minecraft.client.main.Main", JavaMajor==25, JavaComponent=="java-runtime-epsilon"
    // contém lib Key "org.lwjgl:lwjgl:natives-linux"; NÃO contém "...natives-windows", "...natives-macos", nem Key terminando em "-arm64"
    // GameArgs não contém "--demo" nem "--quickPlayPath"; JVMArgs não contém "-XstartOnFirstThread"
}
func TestResolveVanilla264Windows(t *testing.T) // contém "org.lwjgl:lwjgl:natives-windows", não contém "natives-windows-arm64"; JVMArgs contém o arg HeapDumpPath
func TestResolveFabric(t *testing.T) {
    // ID=="fabric-loader-0.20.1-26.4"; MainClass=="net.fabricmc.loader.impl.launch.knot.KnotClient"
    // Libraries[0].Key=="org.ow2.asm:asm"; nenhuma Key duplicada
    // JVMArgs contém exatamente "-DFabricMcEmu= net.minecraft.client.main.Main " (com espaços)
    // lib fabric-loader: URL=="https://maven.fabricmc.net/net/fabricmc/fabric-loader/0.20.1/fabric-loader-0.20.1.jar", SHA1 != ""
}
func TestResolveInheritsMismatch(t *testing.T) // quilt (inheritsFrom 26.1) + vanilla 26.4 → erro
```
- [ ] **Step 2:** `go test ./internal/meta/ ./internal/profile/` → FAIL.
- [ ] **Step 3:** Implementar.
- [ ] **Step 4:** `go test ./internal/...` → PASS.
- [ ] **Step 5:** Commit `feat: metadata types and profile resolution`.

---

### Task 3: Downloader

**Files:**
- Create: `internal/download/download.go`, `internal/download/download_test.go`

**Interfaces:**
- Produces:
```go
type Item struct { URL, Dest string; SHA1 string; Size int64 } // Dest absoluto
type Progress struct { Done, Total int; BytesDone, BytesTotal int64 }
type Downloader struct {
    HTTP *http.Client
    Workers int            // 0 → 8
    Backoff []time.Duration // nil → {1s, 3s, 9s}; testes passam {0,0,0}
}
func (d *Downloader) Run(ctx context.Context, items []Item, onProgress func(Progress)) error
```
Comportamento (spec §9): pular se o Dest existe e (SHA1 bate, ou sem SHA1 e tamanho > 0). Baixar em `Dest+".part"` com sha1 em streaming. Mismatch ou status ≠ 200 → retry. Esgotou → erro com URL. `os.Rename` no fim. Criar diretórios. `onProgress` throttled (~100ms) + uma chamada final. Cancelar `ctx` interrompe tudo.

- [ ] **Step 1: Testes** (com `httptest.Server`)
```go
func TestDownloadsAndVerifies(t *testing.T)     // 20 itens, sha1 correto → todos existem, nenhum .part sobra
func TestSkipsExistingValid(t *testing.T)       // arquivo pré-existente correto → servidor recebe 0 requests
func TestReplacesCorruptExisting(t *testing.T)  // arquivo existente com conteúdo errado → rebaixado
func TestRetryAfter500(t *testing.T)            // 1ª resposta 500, 2ª 200 → sucesso
func TestShaMismatchFails(t *testing.T)         // servidor sempre manda conteúdo errado → erro contendo a URL, Dest não existe
func TestStalePartIgnored(t *testing.T)         // Dest+".part" lixo pré-existente → resultado correto
func TestNoShaSkipIfNonEmpty(t *testing.T)      // SHA1 "" e arquivo existente não vazio → 0 requests
func TestCancel(t *testing.T)                   // ctx cancelado → retorna context.Canceled rápido
```
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** `go test -race ./internal/download/` → PASS.
- [ ] **Step 5:** Commit `feat: parallel verified downloader`.

---

### Task 4: Clientes de metadados com cache

**Files:**
- Create: `internal/meta/client.go`, `internal/meta/client_test.go`, `internal/meta/version_compare.go`

**Interfaces:**
- Consumes: `ParseVersion`, `VersionJSON`.
- Produces:
```go
type ManifestVersion struct { ID, Type, URL, SHA1 string; ReleaseTime time.Time }
type Manifest struct { Latest struct{ Release string }; Versions []ManifestVersion }
type LoaderVersion struct { Version string; Stable bool }
type Client struct {
    HTTP *http.Client
    CacheDir string // <root>/meta
    MojangManifestURL string // padrão "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
    FabricBase string        // padrão "https://meta.fabricmc.net/v2"
    QuiltBase  string        // padrão "https://meta.quiltmc.org/v3"
}
func NewClient(cacheDir string) *Client // preenche os padrões
func (c *Client) Manifest(ctx context.Context) (*Manifest, error)
func (c *Client) Releases(ctx context.Context) ([]ManifestVersion, error) // type=="release" e ReleaseTime >= a de "1.21", na ordem do manifest
func (c *Client) Version(ctx context.Context, id string) (*VersionJSON, error)
func (c *Client) Loaders(ctx context.Context, loaderType, mc string) ([]LoaderVersion, error) // "fabric"|"quilt"; ordenado, mais nova primeiro
func (c *Client) LoaderProfile(ctx context.Context, loaderType, mc, loader string) (*VersionJSON, error)
var ErrNotFound = errors.New("not found") // 404 em LoaderProfile/Loaders
func CompareVersions(a, b string) int // version_compare.go
```
Cache (spec §14): Manifest, Loaders e o `all.json` do Java são "mutáveis": tenta a rede e grava no cache. Se a rede falhar, usa o cache. Sem cache → erro. Version (validar sha1 do manifest) e LoaderProfile são "imutáveis": se estiverem em cache, não vão à rede. Arquivo de cache = `CacheDir/` + caminho derivado da URL (host+path, `/` → subdiretório).
- Fabric `Loaders`: `GET {FabricBase}/versions/loader/{mc}` → `[{loader:{version,stable}}]`, na ordem recebida. Lista vazia → `ErrNotFound`.
- Quilt `Loaders`: mesmo endpoint em `QuiltBase`, mas ordenar com `CompareVersions` decrescente. `Stable = !strings.Contains(version, "-")`.
- `CompareVersions`: separa no primeiro `-` (pré-release). Compara a parte numérica componente a componente como inteiros. Se empatar, sem pré-release > com pré-release; entre duas pré-releases, comparar a string.
- Perfis: `{base}/versions/loader/{mc}/{loader}/profile/json`. 404 → `ErrNotFound`.

- [ ] **Step 1: Testes** (httptest servindo os arquivos de `testdata/` + um manifest mínimo escrito no teste com 26.4, 26.3, 1.21, 1.20.6 e um snapshot)
```go
func TestReleasesFilter(t *testing.T)            // ids == ["26.4","26.3","1.21"]
func TestManifestFallsBackToCache(t *testing.T)  // 1ª chamada ok; servidor fechado; 2ª chamada retorna o mesmo
func TestManifestNoCacheNoNet(t *testing.T)      // erro
func TestVersionCachedNoNetwork(t *testing.T)    // após 1ª chamada, servidor conta 0 requests novos
func TestVersionSha1Mismatch(t *testing.T)       // erro
func TestQuiltLoadersSorted(t *testing.T)        // servidor devolve [0.20.0-beta.9, 0.30.2, 0.29.0, 0.31.0-beta.6] → [0.31.0-beta.6, 0.30.2, 0.29.0, 0.20.0-beta.9]; Stable false só nos beta
func TestLoaderProfile404(t *testing.T)          // errors.Is(err, ErrNotFound)
func TestCompareVersions(t *testing.T)           // "0.30.2">"0.29.10"; "1.0.0">"1.0.0-beta.1"; "0.10.0">"0.9.0"
```
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: metadata clients with cache`.

---

### Task 5: Java runtime gerenciado

**Files:**
- Create: `internal/javart/javart.go`, `internal/javart/javart_test.go`, `internal/javart/override.go`

**Interfaces:**
- Consumes: `download.Downloader`, `download.Item`, `download.Progress`.
- Produces:
```go
type Installer struct {
    HTTP *http.Client
    DL *download.Downloader
    RuntimesDir string // <root>/runtimes
    CacheDir string    // <root>/meta (cache do all.json)
    IndexURL string    // padrão: "https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"
    Platform string    // padrão: "linux" ou "windows-x64" conforme GOOS
}
func (i *Installer) Ensure(ctx context.Context, component string, onProgress func(download.Progress)) (javaExe string, err error)
func JavaExe(runtimeDir string) string // linux: bin/java; windows: bin/javaw.exe
func CheckJava(javaPath string, wantMajor int) error // roda "-version", parse de `version "X...` em stderr; erro PT-BR se X < wantMajor
func ParseJavaMajor(versionOutput string) (int, error)
```
Comportamento (spec §8): `all[Platform][component][0]` → baixar o manifest (validar sha1) → `files`: directory → mkdir; file → Item com `downloads.raw` (+ chmod 0755 se `executable` e não Windows); link → symlink no Linux, cópia do alvo no Windows. Destino `RuntimesDir/<component>/`. Escrever `.version` com `version.name` no fim. Se o `.version` bate e `JavaExe` existe, retorna sem rede. Se o índice falhar na rede, mas o runtime estiver instalado, usa o instalado.

- [ ] **Step 1: Testes** (httptest com um all.json falso e um manifest com 1 dir, 2 files (um executable), 1 link)
```go
func TestEnsureInstalls(t *testing.T)       // arquivos existem; bin/java é 0755 (linux); link aponta para o alvo; .version gravado
func TestEnsureIdempotentOffline(t *testing.T) // 2ª chamada com servidor fechado retorna o mesmo exe
func TestEnsureReinstallsOnNewVersion(t *testing.T)
func TestParseJavaMajor(t *testing.T) // `openjdk version "25.0.1" 2025-10-21` → 25; `java version "1.8.0_401"` → 8; `openjdk version "21" ...` → 21
```
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: managed java runtime`.

---

### Task 6: Montagem do comando + prepare + CLI de desenvolvimento (primeiro launch real)

**Files:**
- Create: `internal/launch/uuid.go`, `internal/launch/args.go`, `internal/launch/prepare.go`, `internal/launch/run.go`, `internal/launch/launch_test.go`, `cmd/zl-cli/main.go`

**Interfaces:**
- Consumes: `meta.Client`, `profile.Resolve`, `profile.Resolved`, `profile.Env`, `download.Downloader`, `javart.Installer`, `paths.ClasspathSep`.
- Produces:
```go
func OfflineUUID(name string) string // spec §10
type Opts struct {
    Root string              // raiz de dados
    InstanceID string
    GameDir string
    PlayerName string
    MemoryMB int
    ExtraJVMArgs []string
    LauncherVersion string
}
func BuildCommand(r *profile.Resolved, javaExe string, o Opts) []string // [javaExe, -Xms512m, -Xmx<M>m, extra..., jvm..., mainClass, game...]
type Phase string // "metadata"|"java"|"libraries"|"client"|"assets"
type PrepareProgress struct { Phase Phase; download.Progress }
type Spec struct { MCVersion, LoaderType, LoaderVersion string; JavaOverride string }
type Launcher struct { Root string; Meta *meta.Client; DL *download.Downloader; Java *javart.Installer }
func NewLauncher(root string) *Launcher
func (l *Launcher) Prepare(ctx context.Context, s Spec, onProgress func(PrepareProgress)) (r *profile.Resolved, javaExe string, err error)
type Process struct { Cmd *exec.Cmd; Done <-chan error; StartedAt time.Time }
func Start(argv []string, gameDir, logPath string) (*Process, error)
```
Detalhes:
- Placeholders e valores: tabela do spec §10, exata. Classpath = `Root/libraries/<Lib.Path>` de cada lib, na ordem, + `Root/versions/<mc>/<mc>.jar` no fim, juntados por `ClasspathSep()`. Placeholder desconhecido → `""` + `log.Printf`.
- `natives_directory` = `Root/natives/<InstanceID>`. `Start` não mexe nele; `Prepare` não; quem chama (CLI/app) faz `os.RemoveAll` + `MkdirAll` antes de `Start`.
- `Prepare`: Version (+ LoaderProfile se o loader não for vanilla) → Resolve(env do GOOS atual) → Java (`JavaOverride` ? `CheckJava` : `Ensure(JavaComponent)`) → libraries → client (`versions/<mc>/<mc>.jar`) → asset index (`assets/indexes/<id>.json`, sha1) → objetos (`https://resources.download.minecraft.net/<hh>/<hash>` → `assets/objects/<hh>/<hash>`). URL base dos assets é campo `Launcher.AssetsBase`.
- `Start`: `exec.Command(argv[0], argv[1:]...)`, `Dir=gameDir` (MkdirAll), stdout+stderr = `*os.File` do log (truncado). No Windows, `SysProcAttr{HideWindow:true, CreationFlags:0x08000000}` (CREATE_NO_WINDOW) em `run_windows.go`. `Done` recebe o resultado de `Wait`.
- `cmd/zl-cli`: flags `-mc` (padrão: latest release), `-loader vanilla|fabric|quilt`, `-loader-version` (padrão: primeiro estável), `-name Steve`, `-instance dev`, `-mem 4096`, `-dry-run` (imprime o argv, um por linha). Usa `paths.Root()`, gameDir `Root/instances/<instance>/minecraft`, log `Root/instances/<instance>/logs/launcher-latest.log`. Imprime progresso em uma linha. Espera o processo e sai com o código dele.

- [ ] **Step 1: Testes**
```go
func TestOfflineUUID(t *testing.T) // "Steve" → "5627dd98-e6be-3c21-b8a8-e92344183641"; "Notch" → "b50ad385-829d-3141-a216-7e7d7539ba7f"
func TestBuildCommandVanilla(t *testing.T) {
    // Resolved de testdata 26.4 (linux), Root "/data root/zl" (COM espaço), Player "Steve", Mem 4096
    // argv[0]==javaExe; contém "-Xmx4096m"; contém "-Djava.library.path=/data root/zl/natives/dev/java" como UM elemento
    // índice de "net.minecraft.client.main.Main" < índice de "--username"; elemento após "--username" == "Steve"
    // elemento após "--uuid" == OfflineUUID("Steve"); após "--accessToken" == "0"; após "--version" == "26.4"
    // elemento após "-cp" termina com "/data root/zl/versions/26.4/26.4.jar"; nenhum elemento contém "${"
}
func TestBuildCommandFabricKeepsSpacedArg(t *testing.T) // contém "-DFabricMcEmu= net.minecraft.client.main.Main "; mainClass Knot; "--version" → "fabric-loader-0.20.1-26.4"
func TestPrepareOffline(t *testing.T) // httptest servindo manifest mínimo + versão com 1 lib + 2 assets + java fake: Prepare termina, arquivos nos caminhos do spec §6, fases emitidas em ordem
```
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** `go test ./... && GOOS=windows go build ./...` → PASS.
- [ ] **Step 5: Launch real (verificação manual, usa rede ~600 MB)**
Run: `go run ./cmd/zl-cli -loader vanilla -name Steve -instance dev` e, depois, `-loader fabric -instance devfab`.
Esperado: a janela do jogo abre e o log `instances/dev/logs/launcher-latest.log` contém `Setting user: Steve`. Fechar o jogo pela janela; o CLI sai com 0. Se falhar, corrigir até funcionar e registrar no commit o que mudou em relação ao spec.
- [ ] **Step 6:** Commit `feat: launch command, prepare pipeline and dev CLI`.

---

### Task 7: Instâncias e settings

**Files:**
- Create: `internal/instance/instance.go`, `internal/instance/settings.go`, `internal/instance/slug.go`, `internal/instance/sysinfo_linux.go`, `internal/instance/sysinfo_windows.go`, `internal/instance/instance_test.go`

**Interfaces:**
- Produces:
```go
type Loader struct { Type string `json:"type"`; Version string `json:"version"` }
type Instance struct { // JSON exatamente como no spec §6
    ID string `json:"-"`
    FormatVersion int; Name string; MinecraftVersion string; Loader Loader
    MemoryMB int; JavaPathOverride string; ExtraJVMArgs []string
    CreatedAt time.Time; LastPlayedAt *time.Time
}
type Store struct { Root string } // instâncias em Root/instances
func (s *Store) List() ([]Instance, error)         // ordena por LastPlayedAt desc, depois Name
func (s *Store) Get(id string) (*Instance, error)
func (s *Store) Create(in Instance) (*Instance, error) // gera ID = Slug(Name)+"-"+4 hex; cria minecraft/
func (s *Store) Save(in *Instance) error           // atômico
func (s *Store) Duplicate(id, newName string) (*Instance, error) // copia diretório inteiro exceto logs/
func (s *Store) Delete(id string) error
func (s *Store) Dir(id string) string; func (s *Store) GameDir(id string) string
func (s *Store) UniqueName(name string) string     // "X", "X (2)", "X (3)"...
func Slug(name string) string                      // spec §14
type Settings struct { PlayerName string `json:"playerName"`; DefaultMemoryMB int `json:"defaultMemoryMB"` }
func LoadSettings(root string) (*Settings, error); func SaveSettings(root string, s *Settings) error
func ValidPlayerName(n string) bool                // ^[A-Za-z0-9_]{3,16}$
func TotalRAMMB() int                              // linux: /proc/meminfo; windows: GlobalMemoryStatusEx via syscall
func DefaultMemoryMB(totalMB int) int              // clamp(total/4, 2048, 6144), arredondado para baixo a múltiplo de 512
func MaxMemoryMB(totalMB int) int                  // total-2048, mínimo 2048
func FreeDiskMB(path string) (int64, error)        // linux: syscall.Statfs; windows: GetDiskFreeSpaceExW
```

- [ ] **Step 1: Testes**
```go
func TestSlug(t *testing.T) // "Survival com amigos"→"survival-com-amigos"; "Café ☕"→"cafe"; "???"→"instancia"; 50×"a" → 32 chars; "CON"→"con"
func TestCreateListGetDelete(t *testing.T)
func TestSaveIsAtomicAndRoundTrips(t *testing.T) // nenhum arquivo temp sobra; JSON tem "formatVersion":1 e "loader":{"type":..}
func TestUniqueName(t *testing.T)
func TestDuplicateSkipsLogs(t *testing.T)
func TestValidPlayerName(t *testing.T) // "Steve" ok; "ab" no; "nome com espaço" no; 17 chars no; "a_b_9" ok
func TestDefaultMemory(t *testing.T) // 8192→2048; 16384→4096; 32768→6144; 4096→2048; 18000→4096
```
- [ ] **Step 2:** FAIL. **Step 3:** implementar (`golang.org/x/text/unicode/norm` para o NFD). **Step 4:** `go test ./... && GOOS=windows go build ./...` → PASS.
- [ ] **Step 5:** Commit `feat: instance store and settings`.

---

### Task 8: Export / Import

**Files:**
- Create: `internal/exportimport/export.go`, `internal/exportimport/import.go`, `internal/exportimport/exportimport_test.go`

**Interfaces:**
- Consumes: `instance.Store`, `instance.Instance`, `instance.MaxMemoryMB`, `instance.TotalRAMMB`.
- Produces:
```go
type ExportOptions struct { IncludeOptions bool; IncludeSaves bool } // padrão UI: true, false
func Export(s *instance.Store, id string, opt ExportOptions, destZip string, launcherVersion string) error
func Import(s *instance.Store, zipPath string) (*instance.Instance, error)
const MaxUncompressed = 4 << 30; const MaxEntries = 100000
```
Formato e regras: spec §11, exatas. `zlauncher-instance.json` = instance.json sem `javaPathOverride` + `"exportedBy":"zlauncher <versão>"`. Import valida antes de criar a instância (passo 1: varrer todas as entradas; passo 2: extrair em diretório temp dentro de `Root/instances`; passo 3: rename). Em caso de erro, nada fica para trás. Entrada inválida = caminho absoluto, começa com `/` ou `\`, tem letra de drive (`C:`), contém `..` após `path.Clean`, nome com `\`, symlink (mode), fora de `minecraft/` (exceto o json). `memoryMB` limitado por `MaxMemoryMB(TotalRAMMB())`. `loader.type` fora de vanilla/fabric/quilt → erro PT-BR. A resolução da loader que sumiu fica para o Prepare (Task 9).

- [ ] **Step 1: Testes**
```go
func TestRoundTrip(t *testing.T) // mods/a.jar, config/x.toml, options.txt, saves/w/level.dat, logs/l.txt → export(IncludeSaves:false) → import: tem mods/config/options; não tem saves nem logs; nome "X (2)" se já existir
func TestExportUsesForwardSlashes(t *testing.T)
func TestExportOmitsJavaOverride(t *testing.T)
func TestImportRejectsZipSlip(t *testing.T)   // entradas "minecraft/../../evil.txt", "/abs.txt", "C:/x.txt", "minecraft\\..\\evil" → erro; nenhum arquivo fora de Root; Root/instances sem diretório novo
func TestImportRejectsSymlink(t *testing.T)
func TestImportRejectsMissingManifest(t *testing.T)
func TestImportRejectsUnknownLoader(t *testing.T) // "forge"
func TestImportClampsMemory(t *testing.T)
```
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: instance export/import`.

---

### Task 9: Fachada da aplicação

**Files:**
- Create: `internal/app/app.go`, `internal/app/app_test.go`

**Interfaces:**
- Consumes: tudo acima.
- Produces (métodos públicos = API que a UI chama; tipos simples serializáveis):
```go
type Event struct { Name string; Data any }
type App struct { /* root, store, launcher, running map[id]*launch.Process, mu */ ; Emit func(Event) }
func New(root string, emit func(Event)) (*App, error)
func (a *App) GetSettings() (instance.Settings, error)
func (a *App) SetPlayerName(name string) error              // valida; erro PT-BR "Nome inválido: use 3 a 16 letras, números ou _"
func (a *App) ListInstances() ([]InstanceView, error)        // InstanceView{ID, Name, MinecraftVersion, LoaderType, LoaderVersion, MemoryMB, Running bool}
func (a *App) EnsureFirstInstance(ctx context.Context) error // se não há instâncias: cria "Minecraft <latest>" vanilla (spec §12)
func (a *App) ListMinecraftVersions(ctx context.Context, loaderType string) ([]string, error) // quilt: só versões cujo Loaders != ErrNotFound (fazer em paralelo, limite 8)
func (a *App) ListLoaderVersions(ctx context.Context, loaderType, mc string) ([]meta.LoaderVersion, error)
func (a *App) CreateInstance(req InstanceRequest) (InstanceView, error) // InstanceRequest{Name, MinecraftVersion, LoaderType, LoaderVersion("": primeiro estável), MemoryMB(0: padrão), JavaPathOverride, ExtraJVMArgs}
func (a *App) UpdateInstance(id string, req InstanceRequest) (InstanceView, error)
func (a *App) DuplicateInstance(id string) (InstanceView, error)
func (a *App) DeleteInstance(id string) error                // erro se Running
func (a *App) ExportInstance(id, destZip string, opt exportimport.ExportOptions) error
func (a *App) ImportInstance(zipPath string) (InstanceView, error)
func (a *App) Play(id string) error  // assíncrono: retorna logo; emite eventos abaixo
func (a *App) CancelPrepare(id string)
func (a *App) ForceStop(id string) error
func (a *App) InstanceDir(id string) string; func (a *App) LogPath(id string) string
func (a *App) SystemInfo() SystemInfo // {TotalRAMMB, DefaultMemoryMB, MaxMemoryMB}
```
Eventos (Name → Data):
- `prepare:progress` → `{id, phase, done, total, bytesDone, bytesTotal}`
- `game:started` → `{id}`
- `game:exited` → `{id, code, crashed bool}`. `crashed` = código ≠ 0 e duração < 30s.
- `error` → `{id, message}`, com mensagem PT-BR do spec §9.

`Play` (spec §5, §9, §14): nome de jogador inválido → erro. Instância já rodando → erro "Esta instância já está aberta". Livre < 2048 MB em Root → erro "Pouco espaço em disco". Prepare: se `LoaderProfile` der `ErrNotFound`, troca pela primeira loader estável, salva e emite `error` com aviso não bloqueante `{id, message:"Versão do loader indisponível; usando <v>", warning:true}`. Erro de rede sem cache → "Sem conexão. Na primeira vez é preciso internet para baixar o jogo.". Depois limpa os natives, `Start`, atualiza `LastPlayedAt`. Erros técnicos vão para `log` + log da instância; a UI recebe só a mensagem amigável.

- [ ] **Step 1: Testes** (com `Launcher` apontando para httptest como na Task 6, e um "java" fake: script shell que dorme 1s e sai 0, ou sai 1 imediatamente)
```go
func TestPlayEmitsSequence(t *testing.T)     // prepare:progress… → game:started → game:exited{code:0, crashed:false}
func TestPlayCrashDetected(t *testing.T)     // java fake sai 1 → crashed:true
func TestPlayRejectsInvalidName(t *testing.T)
func TestPlayRejectsWhileRunning(t *testing.T)
func TestLoaderFallbackOn404(t *testing.T)   // instance.json passa a ter a nova versão; evento warning
func TestEnsureFirstInstance(t *testing.T)   // cria uma; segunda chamada não cria outra
```
(Testes com o java fake são `//go:build linux`.)
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** `go test -race ./...` → PASS.
- [ ] **Step 5:** Commit `feat: app facade`.

---

### Task 10: Shell Wails v3 + UI Svelte

**Pré-requisito (máquina do dev Linux):** `libwebkit2gtk-4.1-dev` instalado e `go install github.com/wailsapp/wails/v3/cmd/wails3@latest`. Confirmar o layout do template e os comandos na doc do Wails v3 (`wails3 init -t svelte-ts`, bindings, eventos) antes de escrever código. Não adivinhar a API do v3.

**Files:**
- Create: `cmd/zlauncher/main.go` (ou o layout que o template do Wails v3 exigir, documentado no commit), `internal/app/wails.go` se necessário (adaptador `Emit` → eventos Wails), `frontend/**`, `Taskfile.yml`/build config do template, `README.md`

**Interfaces:**
- Consumes: `app.App` inteiro (Task 9) exposto como serviço Wails. Diálogos nativos do Wails para escolher zip (import), destino (export) e Java próprio. "Abrir pasta" via `exec` de `xdg-open`/`explorer` em `internal/app` (`OpenInstanceDir(id)`, `OpenLog(id)`).

UI (spec §12, exatamente):
- Tela principal: cabeçalho "zlauncher" + campo "Jogador" (salva ao perder o foco; erro inline se inválido). Lista de instâncias (nome; "26.4 · Fabric"), clicar seleciona. Botões "+ Nova instância" e "Importar". Rodapé com o botão grande "JOGAR" para a instância selecionada. Durante o prepare, o rodapé vira barra de progresso com texto da fase (`Baixando Java`, `Baixando bibliotecas`, `Baixando o jogo`, `Baixando assets 812/4210`) + "Cancelar". Enquanto roda: "Jogando…".
- Menu "⋯" por instância: Editar, Duplicar, Exportar (diálogo com checkboxes "Incluir configurações (options.txt)" marcado e "Incluir mundos" desmarcado), Abrir pasta, Forçar fechar (só rodando), Excluir (confirmação "Excluir <nome>? Isso apaga mundos e mods desta instância.").
- Modal Nova/Editar: Nome, Versão (dropdown, padrão = primeira da lista), Loader (Vanilla/Fabric/Quilt). "Avançado" recolhido: versão do loader, memória (slider 2048..Max, passo 512), Java próprio (caminho + botão escolher), args JVM extras (um por linha). Quilt sem versões → texto "Quilt ainda não suporta esta versão".
- Erros: toast/banner com a mensagem amigável. Em `game:exited{crashed}`: banner "O jogo fechou com erro" + botão "Ver log".
- No primeiro uso: chamar `EnsureFirstInstance`; se o nome estiver vazio, destacar o campo Jogador e desabilitar JOGAR.
- Visual: simples, modo escuro, fonte do sistema, sem libs de UI.

- [ ] **Step 1:** Scaffold pelo template Svelte do Wails v3. `wails3 dev` abre a janela vazia.
- [ ] **Step 2:** Registrar `App` como serviço e gerar os bindings. Ligar `Emit` aos eventos Wails.
- [ ] **Step 3:** Implementar as telas acima.
- [ ] **Step 4: Verificação manual:** `wails3 dev` → apagar `~/.local/share/zlauncher` → abrir: instância padrão criada, JOGAR desabilitado até digitar o nome → JOGAR baixa e abre o jogo → criar instância Fabric → exportar → importar o zip → a cópia aparece como "X (2)" e joga.
- [ ] **Step 5:** `README.md`: o que é, pré-requisitos de build (Go 1.25, Node, webkit2gtk-4.1-dev), `wails3 dev`, `wails3 build`, onde ficam os dados.
- [ ] **Step 6:** Commit `feat: wails shell and svelte ui`.

---

### Task 11: Build Windows e release

**Files:**
- Modify: build config do Wails/Taskfile, `README.md`

- [ ] **Step 1:** `GOOS=windows GOARCH=amd64 go build ./internal/... ./cmd/zl-cli` → sucesso (checa que o core compila para Windows).
- [ ] **Step 2:** Gerar o `.exe` portátil do Wails v3 para Windows a partir do Linux, seguindo a doc do v3 (cross-compile ou o caminho Docker documentado). Se não for viável a partir do Linux, adicionar um workflow de CI com runner Windows (`.gitea/workflows/build.yml` ou `.github/workflows/build.yml`) que roda o build e publica o artefato. Documentar no README o caminho escolhido.
- [ ] **Step 3:** Build Linux: binário + `.tar.gz` em `build/`.
- [ ] **Step 4:** Commit `build: windows and linux release artifacts`.
