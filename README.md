# zlauncher

Launcher simples de Minecraft Java (Linux x64 e Windows x64) construído com Go, Wails v3 e Svelte 5.

## Recursos

- Múltiplas instâncias (criar, editar, duplicar, excluir, abrir pasta).
- Suporte a **Vanilla** e **Fabric** (versões de release do Minecraft ≥ 1.21).
- Modo offline (apenas nome do jogador).
- Gerenciamento automático do runtime Java oficial da Mojang.
- Exportação e importação de instâncias em `.zip`.
- Instalação 100% portátil.

## Layout portátil de dados

Todos os dados do launcher ficam ao lado do executável em `<dir-do-executável>/data` (ou no caminho definido pela variável de ambiente `ZLAUNCHER_ROOT` durante o desenvolvimento):

```text
<dir-do-executável>/data/
  settings.json
  webview/                   # cache e dados da WebView (WebKitGTK / WebView2)
  meta/                      # cache de metadados Mojang / Fabric / Java
  libraries/
  versions/
  assets/
  runtimes/                  # Java gerenciado por componente
  natives/
  instances/<instance-id>/
    instance.json
    minecraft/               # mods, config, saves, resourcepacks, options.txt
    logs/launcher-latest.log
```

## Pré-requisitos de build

- **Go** (1.26+; `go.mod` usa `GOTOOLCHAIN=auto`)
- **Node.js** e **npm** (para o frontend Svelte 5 + Vite)
- **Linux (GTK3 + WebKitGTK):** `libgtk-3-dev` e `libwebkit2gtk-4.1-dev` (Debian/Ubuntu) ou pacotes equivalentes na sua distro.

## Desenvolvimento e build

Instale as dependências do frontend na primeira vez:

```sh
npm --prefix frontend install
```

Comandos disponíveis via `Makefile`:

- `make dev` — compila o frontend e executa o launcher usando `build/data` como diretório de dados (`ZLAUNCHER_ROOT`).
- `make app` — gera o binário de produção em `build/zlauncher` (no Linux usa `-tags gtk3,production`).
- `make check` — executa checagem e build do frontend, `gofmt`, `go vet`, `go test -race ./...` e cross-build para Windows (`GOOS=windows GOARCH=amd64`).
- `make cli` — gera o CLI de desenvolvimento em `build/zl-cli`.
