# zlauncher

Launcher simples de Minecraft Java (Linux x64 e Windows x64) construído com Go, Wails v3 e Svelte 5.

## Recursos

- Múltiplas instâncias (criar, editar, duplicar, excluir, abrir pasta).
- Suporte a **Vanilla** e **Fabric** (versões de release do Minecraft ≥ 1.21).
- Modo offline (apenas nome do jogador).
- Gerenciamento automático do runtime Java oficial da Mojang.
- Exportação e importação de instâncias em `.zip`.
- Mods via Modrinth por instância (instâncias Fabric).
- Exportação e importação de modpacks .mrpack.
- Criação de instância a partir de modpacks do Modrinth.
- Cópia de mundos entre instâncias.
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
- `make release-linux` — gera o binário otimizado de produção em `build/zlauncher` (`-tags gtk3,production -ldflags "-s -w"`) e empacota `build/zlauncher-linux-amd64.tar.gz`.
- `make release-windows` — gera o executável GUI portátil `build/zlauncher.exe` (`-tags production -ldflags "-s -w -H windowsgui"`).
- `make release` — executa `release-linux` e `release-windows` para gerar todos os artefatos de distribuição em `build/`.

## Builds de release (Linux e Windows)

Os dois artefatos de distribuição podem ser gerados diretamente a partir de uma máquina Linux:

```sh
make release
```

- **Linux (`build/zlauncher-linux-amd64.tar.gz`):** contém o binário `zlauncher` compilado com `-tags gtk3,production`. Basta extrair em qualquer diretório e executar `./zlauncher`.
- **Windows (`build/zlauncher.exe`):** o cross-compile a partir do Linux funciona diretamente com `CGO_ENABLED=0 GOOS=windows GOARCH=amd64` (sem necessidade de MinGW ou Docker), pois o backend Windows do Wails v3 usa chamadas Win32/WebView2 em Go puro. No Windows, basta executar `zlauncher.exe` (requer WebView2 Runtime, já incluso no Windows 10/11).

Ambos os artefatos são 100% portáteis: todos os dados (instâncias, mundos, mods, bibliotecas, Java gerenciado e cache da WebView) são gravados em `<dir-do-executável>/data`.

### Code signing policy

Free code signing provided by [SignPath.io](https://about.signpath.io/), certificate by [SignPath Foundation](https://signpath.org/).

Os executáveis Windows publicados nas releases do GitHub são gerados pelo workflow `.github/workflows/release.yaml` a partir deste repositório e assinados via SignPath após aprovação manual.

- Committers e revisores: Rafael Souza
- Aprovadores: Rafael Souza

Privacidade: este programa não transfere nenhuma informação para outros sistemas em rede, exceto quando solicitado pelo usuário ou por quem o instala ou opera (downloads do Minecraft, Java e mods a partir dos serviços oficiais da Mojang, Fabric, Modrinth e GitHub).
