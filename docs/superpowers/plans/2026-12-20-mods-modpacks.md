# Mods, `.mrpack` e modpacks — Plano de implementação

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Gerenciar mods por instância via Modrinth, exportar/importar `.mrpack` e criar instâncias a partir de modpacks do Modrinth.

**Architecture:** A pasta `minecraft/mods/` é a única fonte da verdade; os jars são identificados por sha1 na API do Modrinth, com cache por hash em `data/meta/modrinth/`. Pacote novo `internal/modrinth` (client HTTP fino) e `internal/mods` (pasta, cache, resolução de dependências). O `.mrpack` mora em `internal/exportimport`, para reusar a validação de caminhos e a extração segura que já existem. A UI são modais no padrão do `ExportModal` e do `CopyWorldModal`.

**Tech Stack:** Go 1.26 (stdlib `net/http`, `archive/zip`, `crypto/sha1`, `crypto/sha512`), Wails v3.1.0, Svelte 5 + TS.

**Spec:** `docs/superpowers/specs/2026-12-20-mods-design.md`. Leia o spec antes da sua task; o plano argumenta a partir dele.

## Global Constraints

- Build e testes no Linux sempre com `-tags gtk3`: `go test -tags gtk3 ./internal/<pkg>/ -run <Test> -v`.
- Bindings TS são gerados, nunca editados à mão: `go run -tags gtk3 github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings -ts -f "-tags gtk3" ./...`
- Verificação final de toda task que toca o frontend: `npm --prefix frontend run check` → `0 ERRORS 0 WARNINGS`.
- Base da API: `https://api.modrinth.com/v2`. Todo request ao Modrinth envia `User-Agent: zlauncher/<launcherVersion>`, sem dados pessoais.
- Só Fabric e só Minecraft ≥ 1.21. "Versão suportada" = está na lista de `a.launcher.Meta.Releases(ctx)` (que já corta em 1.21).
- Mensagens ao usuário em português, sem stacktrace nem JSON cru. Textos fixados pelo spec:
  - `"Feche o jogo para alterar os mods"`
  - `"Esse mod não tem versão para Minecraft <mc>"`
  - `"Dependência <nome> não tem versão para Minecraft <mc>"`
  - `"Sem conexão com o Modrinth"`
  - `"Exportar como modpack precisa de internet. Use o export completo."`
  - `"Este modpack usa <loader>, que o zlauncher não suporta."`
  - `"Este modpack não tem versão compatível com o zlauncher."`
- Domínios de download permitidos no `.mrpack`: `cdn.modrinth.com`, `github.com`, `raw.githubusercontent.com`, `gitlab.com`, só `https://`.
- Nenhum elemento novo na tela principal (só itens no menu `⋯` e opções dentro de modais).
- Não adicionar dependências Go nem npm.
- `gofmt` limpo; commit ao fim de cada task, mensagem em inglês no estilo `feat(mods): …`.

## Review Focus

1. **Busca com caracteres especiais** (`"a&b c"`, acentos): a query precisa chegar intacta ao Modrinth (URL-encoding). Teste na Task 1.
2. **Modrinth respondendo 429/5xx**: o usuário vê `"O Modrinth não respondeu. Tente de novo em instantes."`, não o status cru; erro de rede vira `"Sem conexão com o Modrinth"`. Teste na Task 4.
3. **Arquivo de mesmo nome já existe em `mods/` com conteúdo diferente** (dois mods distintos com o mesmo `filename`): instalar não pode sobrescrever em silêncio; erro `"Já existe um arquivo <nome> na pasta de mods"`. Teste na Task 3.
4. **Clique duplo em Instalar / duas operações de mods ao mesmo tempo na mesma instância**: a segunda recebe `"Aguarde a operação atual terminar"`. Teste na Task 4.
5. **`.mrpack` com `modrinth.index.json` gigante ou malformado**: limite de leitura de 16 MiB e erro amigável `"arquivo inválido: modrinth.index.json corrompido"`. Teste na Task 7.

---

## Fase 1 — Mods por instância

### Task 1: Client do Modrinth

**Files:**
- Create: `internal/modrinth/client.go`, `internal/modrinth/types.go`
- Test: `internal/modrinth/client_test.go`

**Interfaces:**
- Produces:
  ```go
  package modrinth
  const DefaultBaseURL = "https://api.modrinth.com/v2"
  var ErrNotFound = errors.New("modrinth: not found")
  type StatusError struct{ Code int }        // non-2xx except 404; Error() "modrinth: HTTP <code>"
  type Client struct { HTTP *http.Client; BaseURL, UserAgent string }
  func New(userAgent string) *Client          // BaseURL=DefaultBaseURL, HTTP=&http.Client{Timeout: 30 * time.Second}
  func (c *Client) Search(ctx context.Context, query string, facets [][]string, limit int) ([]SearchHit, error)   // GET /search?query=&facets=<json>&limit=
  func (c *Client) ProjectVersions(ctx context.Context, projectID string, loaders, gameVersions []string) ([]Version, error) // GET /project/{id}/version?loaders=<json>&game_versions=<json>&include_changelog=false ; nil slice → param omitted
  func (c *Client) Version(ctx context.Context, id string) (*Version, error)          // GET /version/{id}
  func (c *Client) VersionsByHashes(ctx context.Context, sha1s []string) (map[string]Version, error) // POST /version_files {"hashes":[…],"algorithm":"sha1"}; empty input → empty map, no request
  func (c *Client) Projects(ctx context.Context, ids []string) ([]Project, error)     // GET /projects?ids=<json>; empty input → nil, no request
  type SearchHit struct { ProjectID string `json:"project_id"`; Slug, Title, Description string; IconURL string `json:"icon_url"`; Downloads int }
  type Version struct { ID string; ProjectID string `json:"project_id"`; Name string; VersionNumber string `json:"version_number"`; VersionType string `json:"version_type"`; DatePublished time.Time `json:"date_published"`; GameVersions []string `json:"game_versions"`; Loaders []string; Files []File; Dependencies []Dependency }
  type File struct { URL, Filename string; Primary bool; Size int64; Hashes Hashes }
  type Hashes struct { SHA1 string `json:"sha1"`; SHA512 string `json:"sha512"` }
  type Dependency struct { VersionID string `json:"version_id"`; ProjectID string `json:"project_id"`; DependencyType string `json:"dependency_type"` }
  type Project struct { ID, Slug, Title string; IconURL string `json:"icon_url"` }
  ```
  (Campos sem tag explícita usam tag json minúscula igual ao nome: `title`, `slug`, `url`, `filename`, `primary`, `size`, `hashes`, `files`, `dependencies`, `loaders`, `downloads`, `description`, `id`, `name`.)

- [ ] **Step 1: Write failing tests** em `client_test.go` usando `httptest.NewServer`, com `c := New("zlauncher/test"); c.BaseURL = srv.URL`:
  - `TestSearchSendsQueryFacetsAndUserAgent`: chama `Search(ctx, "a&b c", [][]string{{"project_type:mod"},{"categories:fabric"},{"versions:26.4"}}, 20)`; o handler afirma `r.URL.Path == "/search"`, `r.URL.Query().Get("query") == "a&b c"`, `r.URL.Query().Get("facets") == `+"`"+`[["project_type:mod"],["categories:fabric"],["versions:26.4"]]`+"`"+`, `limit == "20"`, `r.Header.Get("User-Agent") == "zlauncher/test"`; responde `{"hits":[{"project_id":"AANobbMI","title":"Sodium","icon_url":"https://x/i.png","downloads":5}]}`; o teste afirma 1 hit com esses valores.
  - `TestProjectVersionsParams`: `ProjectVersions(ctx, "P1", []string{"fabric"}, []string{"26.4"})` → query `loaders == `+"`"+`["fabric"]`+"`"+`, `game_versions == `+"`"+`["26.4"]`+"`"+`, `include_changelog == "false"`; com `gameVersions == nil` o param `game_versions` não existe.
  - `TestVersionsByHashes`: handler afirma `POST /version_files`, body JSON `{"hashes":["h1"],"algorithm":"sha1"}`; responde `{"h1":{"id":"V1","project_id":"P1","version_number":"1.0"}}`; resultado `m["h1"].ProjectID == "P1"`. Com entrada vazia o handler não é chamado.
  - `TestStatusErrors`: 404 → `errors.Is(err, ErrNotFound)`; 429 → `errors.As(err, &se)` com `se.Code == 429`.
- [ ] **Step 2:** `go test -tags gtk3 ./internal/modrinth/ -v` → FAIL (package não compila).
- [ ] **Step 3:** Implementar `types.go` e `client.go` conforme Interfaces. Um helper `do(ctx, method, path string, query url.Values, body any, out any) error` faz request, seta `User-Agent` (e `Content-Type: application/json` com body), mapeia status e decodifica JSON. Arrays em query são `json.Marshal` do slice.
- [ ] **Step 4:** `go test -tags gtk3 ./internal/modrinth/ -v` → PASS.
- [ ] **Step 5:** Commit `feat(modrinth): minimal API client`.

### Task 2: Pasta de mods e cache por hash

**Files:**
- Create: `internal/mods/mods.go`, `internal/mods/cache.go`
- Test: `internal/mods/mods_test.go`

**Interfaces:**
- Produces:
  ```go
  package mods
  type Mod struct {
      File          string `json:"file"`          // base name in mods/, e.g. "sodium.jar" or "sodium.jar.disabled"
      Enabled       bool   `json:"enabled"`
      SHA1          string `json:"sha1"`
      ProjectID     string `json:"projectId"`     // "" when unidentified
      Title         string `json:"title"`         // "" when unidentified
      IconURL       string `json:"iconUrl"`
      VersionNumber string `json:"versionNumber"`
  }
  func Dir(gameDir string) string                                  // filepath.Join(gameDir, "mods")
  func ValidFileName(name string) bool                              // base name only: no "/", "\", not "."/"..", suffix ".jar" or ".jar.disabled"
  func List(gameDir string) ([]Mod, error)                          // *.jar + *.jar.disabled, sorted by File; computes SHA1; missing dir → empty slice
  func SetEnabled(gameDir, file string, enabled bool) (string, error) // rename; returns new name; target exists → error "Já existe um arquivo <name> na pasta de mods"; no-op if already in state
  func Remove(gameDir, file string) error
  type Info struct { ProjectID, Title, IconURL, VersionNumber string }  // json tags camelCase
  type Cache struct{ Dir string }                                    // e.g. <root>/meta/modrinth
  func (c *Cache) Get(sha1 string) (Info, bool)
  func (c *Cache) Put(sha1 string, in Info) error                    // writes <Dir>/<sha1>.json via paths.WriteAtomic
  ```
  `SetEnabled` e `Remove` retornam `errors.New("Arquivo de mod inválido")` quando `!ValidFileName(file)` ou o arquivo não existe.

- [ ] **Step 1: Write failing tests:**
  - `TestListMods`: cria em `mods/` `a.jar` ("A"), `b.jar.disabled` ("B"), `notes.txt`, subpasta `x.jar/`; `List` retorna 2 itens: `{File:"a.jar", Enabled:true, SHA1: sha1("A")}`, `{File:"b.jar.disabled", Enabled:false}`. Sem pasta `mods/` → `[]Mod{}` e nil.
  - `TestSetEnabled`: `SetEnabled(g, "a.jar", false)` → `"a.jar.disabled"`, arquivo renomeado; de volta com `true` → `"a.jar"`. Com `a.jar` e `a.jar.disabled` ambos existentes, `SetEnabled(g,"a.jar",false)` → erro contendo `"Já existe"`.
  - `TestRemoveRejectsBadNames`: `Remove(g, "../instance.json")`, `Remove(g, "notes.txt")`, `Remove(g, "sub/a.jar")` → erro; `Remove(g, "a.jar")` apaga.
  - `TestCacheRoundTrip`: `Put("abc", Info{ProjectID:"P", Title:"Sodium"})`, `Get("abc")` → igual, `true`; `Get("zzz")` → `false`. `Get` com sha1 contendo `/` → `false` (não lê fora do Dir).
- [ ] **Step 2:** `go test -tags gtk3 ./internal/mods/ -v` → FAIL.
- [ ] **Step 3:** Implementar. Cache rejeita sha1 que não seja hex `[0-9a-f]{40}` (em Get e Put).
- [ ] **Step 4:** `go test -tags gtk3 ./internal/mods/ -v` → PASS.
- [ ] **Step 5:** Commit `feat(mods): mods folder listing, toggle, remove and hash cache`.

### Task 3: Identificação e plano de instalação

**Files:**
- Create: `internal/mods/identify.go`, `internal/mods/install.go`
- Test: `internal/mods/install_test.go`

**Interfaces:**
- Consumes: Task 1 (`modrinth.Client`, `Version`, `File`), Task 2 (`Mod`, `Cache`, `Info`, `Dir`), `download.Downloader`/`download.Item` existentes.
- Produces:
  ```go
  func Identify(ctx context.Context, c *modrinth.Client, cache *Cache, list []Mod) []Mod
      // fills ProjectID/Title/IconURL/VersionNumber: cache first; missing hashes → one VersionsByHashes + one Projects call; Put results in cache.
      // Any network/API error → returns list with whatever the cache had. Never returns error.
  func PickVersion(vs []modrinth.Version, accept func(modrinth.Version) bool) (modrinth.Version, bool)
      // among accepted (nil accept = all): newest DatePublished with VersionType=="release"; else newest of any type; none → false.
  func PrimaryFile(v modrinth.Version) (modrinth.File, bool) // Primary==true, else Files[0]; no files → false
  type InstallPlan struct {
      Files    []modrinth.File // to download into mods/
      Reenable []string        // disabled files (base names) to rename back to .jar
  }
  func PlanInstall(ctx context.Context, c *modrinth.Client, projectID, mcVersion string, installed []Mod) (InstallPlan, error)
  func ApplyInstall(ctx context.Context, gameDir string, dl *download.Downloader, p InstallPlan) error
  type NoVersionError struct { Name, MC string; Dependency bool }
      // Error(): Dependency → "Dependência <Name> não tem versão para Minecraft <MC>"; else "Esse mod não tem versão para Minecraft <MC>"
  ```
- Algoritmo `PlanInstall` (não óbvio pela assinatura):
  ```
  installedByProject := map projectID → Mod (only identified mods)
  visited := set
  var visit(projectID, versionID string, isDep bool) error:
      if visited[projectID] { return nil }; visited[projectID] = true
      if m, ok := installedByProject[projectID]; ok {
          if !m.Enabled { plan.Reenable = append(plan.Reenable, m.File) }
          return nil
      }
      var v modrinth.Version
      if versionID != "" { v = c.Version(versionID) }
      else { vs = c.ProjectVersions(projectID, ["fabric"], [mcVersion]); v, ok = PickVersion(vs, nil)
             if !ok { name := title from c.Projects([projectID]) (fallback projectID); return &NoVersionError{name, mcVersion, isDep} } }
      f, ok := PrimaryFile(v); if !ok → same NoVersionError
      plan.Files = append(plan.Files, f)
      for d in v.Dependencies where d.DependencyType=="required" && d.ProjectID != "": visit(d.ProjectID, d.VersionID, true)
  visit(projectID, "", false)
  ```
  Toda a resolução acontece antes de qualquer download. O projeto raiz já instalado e ligado → plano vazio, sem erro.
- `ApplyInstall`: para cada `Files[i]`, `dest := filepath.Join(Dir(gameDir), f.Filename)`; `f.Filename` precisa passar `ValidFileName` (senão erro `"Arquivo de mod inválido"`); se `dest` existe e o sha1 dele ≠ `f.Hashes.SHA1` → erro `"Já existe um arquivo <Filename> na pasta de mods"` **antes** de baixar qualquer coisa; depois `dl.Run(ctx, items, nil)` com `download.Item{URL: f.URL, Dest: dest, SHA1: f.Hashes.SHA1, Size: f.Size}`; por fim `SetEnabled(gameDir, name, true)` para cada `Reenable`.

- [ ] **Step 1: Write failing tests** (servidor `httptest` simulando o Modrinth; os jars são servidos pelo mesmo servidor em `/files/<name>`):
  - `TestPickVersion`: release antiga + beta nova → release; só betas → beta mais nova; vazio → false; `accept` que rejeita tudo → false.
  - `TestPlanInstallResolvesRequiredDeps`: projeto `MOD` versão com deps `[{project_id:"API",dependency_type:"required"},{project_id:"OPT",dependency_type:"optional"}]`; `API` tem versão. Plano tem 2 arquivos (MOD, API), sem OPT.
  - `TestPlanInstallSkipsInstalledAndReenablesDisabled`: `installed` contém `{ProjectID:"API", Enabled:false, File:"api.jar.disabled"}` → `Files` só MOD, `Reenable == ["api.jar.disabled"]`.
  - `TestPlanInstallCycle`: MOD requer API, API requer MOD → termina com 2 arquivos.
  - `TestPlanInstallDepWithoutVersion`: API sem versões (`[]`), `/projects` retorna título `"Fabric API"` → erro `*NoVersionError` com mensagem `"Dependência Fabric API não tem versão para Minecraft 26.4"`.
  - `TestApplyInstallRefusesOverwrite`: `mods/sodium.jar` existe com conteúdo diferente do sha1 do plano → erro contendo `"Já existe um arquivo sodium.jar"`, e nenhum request a `/files/` foi feito.
  - `TestIdentifyUsesCacheAndSurvivesOffline`: com cache preenchido para `sha1(A)` e `c.BaseURL` apontando para servidor fechado → mod A tem Title do cache, mod B fica sem Title, sem pânico.
- [ ] **Step 2:** `go test -tags gtk3 ./internal/mods/ -v` → FAIL.
- [ ] **Step 3:** Implementar conforme Interfaces e algoritmo.
- [ ] **Step 4:** `go test -tags gtk3 ./internal/mods/ -v` → PASS.
- [ ] **Step 5:** Commit `feat(mods): identify by hash and plan installs with dependencies`.

### Task 4: Métodos de mods no `App` + bindings

**Files:**
- Create: `internal/app/mods.go`
- Modify: `internal/app/app.go` (campos novos em `App` e inicialização em `New`)
- Test: `internal/app/mods_test.go`
- Regenerate: `frontend/bindings/**`

**Interfaces:**
- Consumes: Tasks 1–3.
- Produces (expostos ao frontend):
  ```go
  // App fields: modrinth *modrinth.Client; modCache *mods.Cache; modDL *download.Downloader; modOps map[string]bool (guarded by a.mu)
  // New(): modrinth.New("zlauncher/" + defaultLauncherVersion); modCache = &mods.Cache{Dir: filepath.Join(root, "meta", "modrinth")}; modDL = &download.Downloader{}
  func (a *App) ListMods(id string) ([]mods.Mod, error)          // List + Identify with a 3s context.WithTimeout
  func (a *App) SearchMods(id, query string) ([]modrinth.SearchHit, error) // empty/blank query → empty slice; facets project_type:mod, categories:fabric, versions:<mc>; limit 20
  func (a *App) InstallMod(id, projectID string) error
  func (a *App) SetModEnabled(id, file string, enabled bool) error
  func (a *App) RemoveMod(id, file string) error
  func modrinthError(err error) error  // net/url error → "Sem conexão com o Modrinth"; *NoVersionError or message already pt → as is; *modrinth.StatusError or other → "O Modrinth não respondeu. Tente de novo em instantes."
  ```
  Regras comuns: instância precisa existir (`"Instância não encontrada"`) e ser Fabric (`"Mods só funcionam em instâncias Fabric"`). `InstallMod`, `SetModEnabled` e `RemoveMod`:
  - instância rodando ou preparando (`a.running[id] != nil || a.preparing[id] != nil`) → `"Feche o jogo para alterar os mods"`;
  - `a.modOps[id]` já true → `"Aguarde a operação atual terminar"`. Marcar e desmarcar com `defer`, sempre sob `a.mu`.
  `InstallMod` = `ListMods` (para `installed`) → `PlanInstall` → `ApplyInstall`.

- [ ] **Step 1: Write failing tests** reusando `newTestApp` de `app_test.go` (ler para entender) e apontando `a.modrinth.BaseURL` para um `httptest.Server`:
  - `TestModsRequireFabric`: instância vanilla → `ListMods` erro `"Mods só funcionam em instâncias Fabric"`.
  - `TestModOpsBlockedWhileRunning`: `a.running[id] = &launch.Process{}` (ou equivalente usado nos testes existentes) → `RemoveMod` erro `"Feche o jogo para alterar os mods"`.
  - `TestModOpsConcurrent`: `a.modOps[id] = true` antes da chamada → `SetModEnabled` erro `"Aguarde a operação atual terminar"`.
  - `TestModrinthErrorMessages`: servidor responde 429 → `SearchMods` erro `"O Modrinth não respondeu. Tente de novo em instantes."`; BaseURL de servidor fechado → `"Sem conexão com o Modrinth"`.
  - `TestInstallModEndToEnd`: instância fabric 26.4; servidor serve um projeto sem deps e o jar → após `InstallMod`, `ListMods` contém o arquivo com `ProjectID` preenchido.
- [ ] **Step 2:** `go test -tags gtk3 ./internal/app/ -run 'Mod' -v` → FAIL.
- [ ] **Step 3:** Implementar `internal/app/mods.go` e os campos em `app.go`.
- [ ] **Step 4:** `go test -tags gtk3 -race ./internal/app/ -v` → PASS (todos, não só os novos).
- [ ] **Step 5:** Regenerar bindings (comando em Global Constraints). Conferir que `frontend/bindings/zlauncher/internal/app/app.ts` ganhou `ListMods`, `SearchMods`, `InstallMod`, `SetModEnabled`, `RemoveMod` e que existe `frontend/bindings/zlauncher/internal/mods/models.ts` com `Mod`.
- [ ] **Step 6:** Commit `feat(app): expose mod management to the frontend`.

### Task 5: `ModsModal` no frontend

**Files:**
- Create: `frontend/src/lib/ModsModal.svelte`
- Modify: `frontend/src/App.svelte` (import, estado `modsTarget`, item "Mods…" no menu `⋯` só quando `inst.loaderType === "fabric"`, render do modal)

**Interfaces:**
- Consumes: bindings da Task 4. Props: `{ instance: InstanceView; onclose: () => void }`.
- Copiar a estrutura de `frontend/src/lib/CopyWorldModal.svelte` (backdrop, Esc, `errorText`, `.inline-error`, `.modal-actions`).

- [ ] **Step 1:** Implementar o modal com duas seções, **Instalados** e **Buscar** (abas ou empilhadas; o corpo rola se passar da altura):
  - Instalados: carregar `ListMods` no mount; cada linha com ícone (`iconUrl`, ou um quadrado neutro), `title || file`, `versionNumber`, checkbox ligado/desligado (`SetModEnabled`) e botão "Remover" que primeiro pede confirmação inline (`"Remover <nome>?"` com Sim/Não; nunca `window.confirm`). Recarregar a lista após cada ação. Lista vazia: `"Nenhum mod instalado."`
  - Buscar: input com debounce de 300 ms; vazio não chama `SearchMods`. Resultado: ícone, título, descrição (1–2 linhas, cortada com ellipsis), downloads; botão `Instalar` / `Instalando…` / `Instalado` / `Instalado (desligado)`. O estado vem de comparar `hit.project_id` com os `projectId` da lista de instalados. (Os campos de `SearchHit` no TS ficam em snake_case, `project_id` e `icon_url`, porque as tags json seguem a API do Modrinth.) Ignorar respostas velhas com um contador de sequência (como `mcReqSeq` em `InstanceModal.svelte`).
  - Erros de qualquer chamada aparecem em `.inline-error`.
- [ ] **Step 2:** `npm --prefix frontend run check` → `0 ERRORS 0 WARNINGS`; `npm --prefix frontend run build` → OK.
- [ ] **Step 3:** Commit `feat(ui): mods modal`.

## Fase 2 — `.mrpack`

### Task 6: Export `.mrpack`

**Files:**
- Create: `internal/exportimport/mrpack.go` (tipos do índice e helpers de validação compartilhados com a Task 7), `internal/exportimport/mrpack_export.go`
- Modify: `internal/app/app.go` (método `ExportMrpack`), `cmd/zlauncher/dialog.go` (`PickExportMrpack`), `frontend/src/lib/ExportModal.svelte`
- Test: `internal/exportimport/mrpack_test.go`
- Regenerate: bindings

**Interfaces:**
- Consumes: `modrinth.Client.VersionsByHashes` (Task 1), `mods.List` (Task 2).
- Produces:
  ```go
  // mrpack.go
  type MrpackIndex struct {
      FormatVersion int               `json:"formatVersion"`
      Game          string            `json:"game"`
      VersionID     string            `json:"versionId"`
      Name          string            `json:"name"`
      Summary       string            `json:"summary,omitempty"`
      Files         []MrpackFile      `json:"files"`
      Dependencies  map[string]string `json:"dependencies"`
  }
  type MrpackFile struct {
      Path      string            `json:"path"`
      Hashes    map[string]string `json:"hashes"`
      Env       *MrpackEnv        `json:"env,omitempty"`
      Downloads []string          `json:"downloads"`
      FileSize  int64             `json:"fileSize"`
  }
  type MrpackEnv struct { Client string `json:"client"`; Server string `json:"server"` }
  var ErrOffline = errors.New("Exportar como modpack precisa de internet. Use o export completo.")
  // mrpack_export.go
  func ExportMrpack(ctx context.Context, s *instance.Store, id string, includeOptions bool, c *modrinth.Client, destPath string) error
  // app.go
  func (a *App) ExportMrpack(id, destPath string, includeOptions bool) error
  // dialog.go
  func (d *DialogService) PickExportMrpack(defaultName string) (string, error) // same as PickExportZip with ".mrpack" and filter "Modpack (*.mrpack)"
  ```
- Regras do export (spec §9.3): jars **ligados** identificados → `files` (`path` = `"mods/"+filename`, `hashes` sha1+sha512 calculados localmente, `downloads` = `[file.URL]` da versão que bate com o sha1, `fileSize`); não identificados e `.jar.disabled` → `overrides/mods/<nome>`; `config/**` → `overrides/config/**`; `options.txt` se `includeOptions`. `dependencies`: `{"minecraft": mc}` + `"fabric-loader"` se fabric. `name` = nome da instância; `versionId` = `time.Now().UTC().Format("2006-01-02T15-04-05")`. Erro de rede em `VersionsByHashes` → `ErrOffline`. Escrever num `.tmp` e renomear no fim, igual ao `Export` existente; reusar `addDirToZip`/`addFileToZip`.

- [ ] **Step 1: Write failing test** `TestExportMrpack`: instância fabric 26.4 / loader 0.20.1 com `mods/known.jar` (servidor `httptest` responde ao hash dele com uma versão cujo file tem `url` `https://cdn.modrinth.com/data/X/known.jar`), `mods/manual.jar` (hash desconhecido), `mods/off.jar.disabled`, `config/a.toml`, `options.txt`, `saves/W/level.dat`. Exporta com `includeOptions=true`. Afirma: `modrinth.index.json` tem `formatVersion 1`, `game "minecraft"`, `dependencies == {"minecraft":"26.4","fabric-loader":"0.20.1"}`, `files` com 1 entrada `path "mods/known.jar"`, sha1/sha512/fileSize corretos; zip contém `overrides/mods/manual.jar`, `overrides/mods/off.jar.disabled`, `overrides/config/a.toml`, `overrides/options.txt`; **não** contém nada de `saves`. Segundo caso: servidor fechado → `errors.Is(err, ErrOffline)` e o arquivo de destino não existe.
- [ ] **Step 2:** `go test -tags gtk3 ./internal/exportimport/ -run Mrpack -v` → FAIL.
- [ ] **Step 3:** Implementar `mrpack.go`, `mrpack_export.go`, `App.ExportMrpack` (com `context.Background()`; erros que não sejam `ErrOffline` passam por `modrinthError`) e `PickExportMrpack`.
- [ ] **Step 4:** `go test -tags gtk3 ./internal/exportimport/ -v` → PASS.
- [ ] **Step 5:** `ExportModal.svelte`: segmented no topo, `Completo (.zip)` | `Modpack (.mrpack)`, mesmo estilo `.segmented` do `InstanceModal`. Em Modpack: dica `"Leve. Os mods são baixados ao importar."`, esconder o checkbox de mundos, usar `PickExportMrpack` + `ExportMrpack`. Em Completo: comportamento atual, sem mudança.
- [ ] **Step 6:** Regenerar bindings; `npm --prefix frontend run check` → 0/0.
- [ ] **Step 7:** Commit `feat(export): export instance as .mrpack`.

### Task 7: Import `.mrpack`

**Files:**
- Create: `internal/exportimport/mrpack_import.go`
- Modify: `internal/app/app.go` (`ImportInstance` passa a detectar o tipo; evento `import:progress`), `cmd/zlauncher/dialog.go` (filtro de import), `cmd/zlauncher/main.go` (registrar o evento `import:progress`, se os eventos existentes forem registrados lá: seguir o padrão de `game:started`), `frontend/src/App.svelte` (mostrar progresso do import)
- Test: `internal/exportimport/mrpack_test.go`
- Regenerate: bindings

**Interfaces:**
- Consumes: `MrpackIndex`/`MrpackFile` (Task 6), `validateEntryName`, `extractFile`, `isWithinDir`, `MaxEntries`, `MaxUncompressed` (existentes em `import.go`), `download.Downloader`.
- Produces:
  ```go
  func IsMrpack(zipPath string) (bool, error)  // true if zip has root entry "modrinth.index.json"
  type MrpackImportOptions struct {
      DL          *download.Downloader
      SupportedMC func(mc string) bool
      OnProgress  func(download.Progress) // may be nil
  }
  func ImportMrpack(ctx context.Context, s *instance.Store, zipPath string, opt MrpackImportOptions) (*instance.Instance, error)
  func allowedDownload(urls []string) (string, error) // first https URL whose host is in the allowlist; none → error "arquivo inválido: download de origem não permitida"
  // app.go
  type ImportProgressEvent struct { Done int `json:"done"`; Total int `json:"total"` } // event name "import:progress"
  ```
- Ordem de `ImportMrpack` (spec §9.4):
  1. Abrir o zip; `len(zr.File) > MaxEntries` → erro. Ler `modrinth.index.json` com limite de 16 MiB; JSON inválido ou grande demais → `"arquivo inválido: modrinth.index.json corrompido"`.
  2. Validar: `formatVersion == 1`, `game == "minecraft"`; `dependencies["minecraft"]` presente e `SupportedMC` true (senão `"Versão do Minecraft não suportada: <v>"`); qualquer chave além de `minecraft`/`fabric-loader` → `"Este modpack usa <chave>, que o zlauncher não suporta."`; cada `files[].path` passa `validateEntryName("minecraft/"+path)`; cada arquivo não pulado tem `allowedDownload` ok e `hashes["sha1"]` não vazio. Entradas do zip: só `modrinth.index.json`, `overrides/**`, `client-overrides/**`, `server-overrides/**` (ignoradas); cada uma passa `validateEntryName("minecraft/"+<resto>)`; symlinks rejeitados como no import atual.
  3. Criar `tmpDir` em `instances/.import-*` (como `Import`), com `minecraft/`.
  4. Baixar os `files` (pulando `env.client == "unsupported"`) com `opt.DL.Run(ctx, items, opt.OnProgress)`, `Dest` dentro de `tmpDir/minecraft`.
  5. Extrair `overrides/` e depois `client-overrides/` em `tmpDir/minecraft`, respeitando `MaxUncompressed` e `isWithinDir`.
  6. Gravar `instance.json`: `Name = s.UniqueName(index.Name or "Modpack importado")`, loader fabric+versão se houver `fabric-loader`, senão vanilla; `MemoryMB` = default do sistema (`instance.DefaultMemoryMB(instance.TotalRAMMB())`); `ExtraJVMArgs = []string{}`; `FormatVersion = 1`; `CreatedAt = now`. Renomear `tmpDir` para `s.Dir(newID)`.
  7. Qualquer erro → `tmpDir` removido (defer, como em `Import`).
- `App.ImportInstance(zipPath)`: `IsMrpack` → `ImportMrpack` com `SupportedMC` baseado em `a.launcher.Meta.Releases(ctx)` (set de IDs), `DL: a.modDL`, `OnProgress` emitindo `"import:progress"`; senão o fluxo atual. Erros de rede → `modrinthError`.
- **Desvio consciente do spec:** o spec sugeria reusar `prepare:progress`, mas durante o import a instância ainda não existe na lista, então o evento é próprio (`import:progress`) e o progresso aparece no botão Importar.

- [ ] **Step 1: Write failing tests**. Montar o `.mrpack` em memória com `archive/zip`. As URLs do pack usam `https://cdn.modrinth.com/...` (passam na allowlist); no fluxo completo, injetar `DL: &download.Downloader{HTTP: client}`, com um `http.Client` cujo `Transport` redireciona todo request para um `httptest.NewServer` local.

  - `TestAllowedDownload`: `https://cdn.modrinth.com/x` ok; `http://cdn.modrinth.com/x`, `https://evil.com/x`, `https://cdn.modrinth.com.evil.com/x` rejeitados; lista `["https://evil.com/a","https://github.com/b"]` → a do github.
  - `TestImportMrpackHappyPath`: pack com 1 arquivo `mods/a.jar`, `overrides/config/c.toml` = "base", `client-overrides/config/c.toml` = "client", `dependencies {"minecraft":"26.4","fabric-loader":"0.20.1"}` → instância fabric criada, `minecraft/mods/a.jar` com o conteúdo servido, `config/c.toml == "client"`.
  - `TestImportMrpackRejects`: casos de tabela: `path "../x.jar"`, `path "/abs.jar"`, `path "C:/x.jar"`, `dependencies {"minecraft":"26.4","forge":"1"}` (mensagem `"Este modpack usa forge, que o zlauncher não suporta."`), `minecraft "1.20.1"` com `SupportedMC` falso, download `https://evil.com/a.jar`, índice com JSON inválido (mensagem `"arquivo inválido: modrinth.index.json corrompido"`). Em todos: erro, e nenhum diretório novo em `instances/` (nem `.import-*`).
  - `TestImportMrpackSkipsServerOnly`: arquivo com `env {"client":"unsupported","server":"required"}` não é baixado (o handler falha o teste se for chamado).
  - `TestImportMrpackDownloadFailureCleansUp`: servidor responde 500 → erro e `instances/` sem resíduo.
  - `TestMrpackRoundTrip`: exportar (Task 6) e importar de volta → mesma lista de arquivos em `mods/` e mesmo `config/`.
- [ ] **Step 2:** `go test -tags gtk3 ./internal/exportimport/ -run Mrpack -v` → FAIL.
- [ ] **Step 3:** Implementar `mrpack_import.go`.
- [ ] **Step 4:** `go test -tags gtk3 -race ./internal/exportimport/ -v` → PASS.
- [ ] **Step 5:** `App.ImportInstance` + `ImportProgressEvent`; filtro do `PickImportZip` passa a aceitar `*.zip` e `*.mrpack` (título `"Importar instância ou modpack"`; consultar a doc do Wails v3 via Context7 para o separador de padrões em `AddFilter`).
- [ ] **Step 6:** `App.svelte`: ouvir `import:progress`; durante `importing`, o botão mostra `Importando… <done>/<total>` (quando `total > 0`).
- [ ] **Step 7:** Regenerar bindings; `go test -tags gtk3 -race ./internal/app/ -v` → PASS; `npm --prefix frontend run check` → 0/0.
- [ ] **Step 8:** Commit `feat(import): import .mrpack modpacks`.

## Fase 3 — Modpacks no "Nova instância"

### Task 8: Buscar e instalar modpack

**Files:**
- Create: `internal/app/modpacks.go`
- Modify: `frontend/src/lib/InstanceModal.svelte`
- Test: `internal/app/modpacks_test.go`
- Regenerate: bindings

**Interfaces:**
- Consumes: `modrinth.Client.Search`/`ProjectVersions` (Task 1), `mods.PickVersion`/`mods.PrimaryFile` (Task 3), `exportimport.ImportMrpack` + `ImportProgressEvent` (Task 7), `modrinthError` (Task 4).
- Produces:
  ```go
  func (a *App) SearchModpacks(query string) ([]modrinth.SearchHit, error) // blank → empty; facets project_type:modpack, categories:fabric; limit 20
  func (a *App) InstallModpack(projectID, name string) (InstanceView, error)
  ```
- `InstallModpack` (spec §10): `ProjectVersions(projectID, ["fabric"], nil)` → `PickVersion` com `accept` = "algum `GameVersions` está no set de `Releases`" → nenhuma: `"Este modpack não tem versão compatível com o zlauncher."` → `PrimaryFile` → baixar para `os.CreateTemp(filepath.Join(a.root, "tmp"), "modpack-*.mrpack")` (criar `<root>/tmp` com `MkdirAll` antes) via `a.modDL` (com sha1) → `ImportMrpack` (mesmo `OnProgress`/`import:progress`) → `os.Remove` do temporário **sempre** (defer) → se `strings.TrimSpace(name) != ""`, `in.Name = a.store.UniqueName(name)` e `a.store.Save(in)` → `a.toView(*in)`.

- [ ] **Step 1: Write failing tests** em `modpacks_test.go` com `httptest`:
  - `TestInstallModpackPicksCompatibleRelease`: versões: release com `game_versions ["1.20.1"]`, beta com `["26.4"]` → escolhe a beta (única compatível); sem nenhuma compatível → erro `"Este modpack não tem versão compatível com o zlauncher."`.
  - `TestInstallModpackRemovesTempFile`: download do `.mrpack` falha (500) → erro e `<root>/tmp` sem arquivos `modpack-*`.
  - `TestInstallModpackCustomName`: `name = "Meu pack"` → instância criada com esse nome.
- [ ] **Step 2:** `go test -tags gtk3 ./internal/app/ -run Modpack -v` → FAIL.
- [ ] **Step 3:** Implementar `internal/app/modpacks.go`.
- [ ] **Step 4:** `go test -tags gtk3 -race ./internal/app/ -v` → PASS.
- [ ] **Step 5:** `InstanceModal.svelte` (só no modo `create`): o segmented vira 3 opções, `Vanilla | Fabric | Modpack` (`grid-template-columns: 1fr 1fr 1fr`). Em Modpack: some o select de versão e aparece a busca (debounce 300 ms, contador de sequência, resultados com ícone/título/descrição/downloads, item selecionável); o botão principal vira `Instalar` e chama `InstallModpack(selected.project_id, name.trim())`; durante a instalação mostra `Instalando… <done>/<total>` vindo de `import:progress`; `onsaved(view)` no fim. Nome vazio é permitido nesse modo (usa o nome do pack). "Avançado" (memória/JVM) fica escondido em Modpack.
- [ ] **Step 6:** Regenerar bindings; `npm --prefix frontend run check` → 0/0.
- [ ] **Step 7:** Commit `feat(modpacks): create instance from a Modrinth modpack`.

## Task 9: Verificação final

- [ ] **Step 1:** `make check` → termina sem erro (svelte-check 0/0, build, gofmt, vet, `go test -race`, cross-build Windows).
- [ ] **Step 2:** Atualizar `README.md`, seção "Recursos": adicionar `- Mods via Modrinth por instância (instâncias Fabric).`, `- Exportação e importação de modpacks .mrpack.`, `- Criação de instância a partir de modpacks do Modrinth.`
- [ ] **Step 3:** Commit `docs: mention mods and modpacks in README`.
