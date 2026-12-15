# zlauncher — Design (MVP)

Data: 2026-12-15 · Status: rascunho para aprovação

## 1. Intenção

Launcher de Minecraft Java **extremamente simples**, para o autor e alguns amigos.

- Régua de simplicidade: alguém que **nunca jogou Minecraft** precisa conseguir abrir, escolher a instância e jogar, sem saber o que é Java, Fabric ou mod loader.
- O autor é usuário avançado: quer múltiplas instâncias estilo Prism, export/import de instâncias e, depois do MVP, gerenciar mods. Nada disso pode poluir o fluxo do iniciante.
- Compartilhar uma instância tem que ser plug and play: exporta `.zip`, manda pro amigo, o amigo importa e clica Jogar.
- Será implementado majoritariamente por uma LLM local. Este documento é explícito de propósito: URLs, formatos e algoritmos estão descritos com o que foi verificado contra as APIs reais em 2026-12-15.

## 2. Objetivos, não-objetivos, anti-objetivos

**Objetivos (MVP)**
- Linux x64 e Windows x64.
- Versões atuais do Minecraft (releases **≥ 1.21**; não há suporte a versões antigas).
- Loaders: Vanilla, Fabric, Quilt.
- Múltiplas instâncias (criar, renomear, duplicar, excluir, abrir pasta).
- Modo offline (só nome do jogador).
- Java baixado e gerenciado automaticamente pelo launcher.
- Exportar/importar instância em `.zip`.
- Verificações básicas com mensagens claras (ver §9).

**Pós-MVP (planejado, fora do escopo agora)**
- Busca/instalação/atualização de mods via Modrinth API.
- Import/export `.mrpack`.
- Login Microsoft (exige client ID Azure aprovado pela Mojang).

**Não-objetivos**
- macOS, Linux ARM, Windows ARM, x86 32-bit.
- Forge, NeoForge, versões antigas (formato legado de natives/argumentos `minecraftArguments`).
- Snapshots no fluxo padrão (pode existir toggle avançado depois; não no MVP).
- Skins, notícias, temas, CurseForge, modpacks de terceiros.

**Anti-objetivos (falha mesmo que funcione)**
- Iniciante vendo stacktrace, a palavra "classpath" ou tendo que instalar Java manualmente.
- Tela principal com mais que: lista de instâncias, botão Jogar, nome do jogador, botão "nova instância".
- Zip exportado que não funciona em outra máquina/OS (caminhos absolutos, separadores `\`).

## 3. Abordagens consideradas

| Abordagem | Prós | Contras | Decisão |
|---|---|---|---|
| **A) Go + Wails v3 + Svelte 5** | stdlib Go cobre HTTP/zip/tar/sha1/concorrência; UI web; autor já usa Svelte 5; binário único | Linux precisa de webkit2gtk instalado | **Escolhida pelo usuário** |
| B) Rust + Tauri | similar, maduro | core mais verboso, build Windows a partir do Linux mais chato | descartada |
| C) Go + Fyne | sem webview | UI engessada; cgo complica build Windows | descartada |
| Electron / Java+JavaFX | — | pesado / precisa de Java para baixar Java | descartadas |

Java: **gerenciado pelo launcher** (decisão discutida). Detectar Java do sistema em Linux+Windows é mais código e não resolve o caso do iniciante sem Java 21/25. Baixar o runtime da Mojang é um único formato para ambos os OS.

## 4. Stack

- Go (versão estável atual, 1.27.x).
- Wails **v3** (v3.1.0 estável em 2026-11). Builder deve confirmar comandos de build/empacotamento na doc do Wails v3.
- Frontend: Svelte 5 + Vite (template Svelte do Wails). Sem framework de UI pesado; CSS próprio simples.
- Dependências Go: preferir stdlib. Permitido: `github.com/google/uuid` (opcional, pode-se fazer à mão), `golang.org/x/sync/errgroup`.

## 5. Arquitetura

Core em Go 100% independente da UI, testável sem Wails. A camada Wails só expõe métodos e emite eventos de progresso.

```
cmd/zlauncher/            main + bootstrap Wails
internal/paths/           diretórios de dados por OS
internal/meta/            clientes: Mojang manifest/version, Fabric meta, Quilt meta, Java runtime
internal/profile/         merge vanilla+loader -> perfil resolvido; avaliação de rules
internal/download/        fila de downloads paralela com verificação sha1 e retry
internal/javart/          instalação do runtime Java da Mojang
internal/instance/        CRUD de instâncias, instance.json
internal/launch/          monta argumentos e inicia processo
internal/exportimport/    zip export/import
internal/app/             fachada exposta à UI (métodos + eventos)
frontend/                 Svelte
```

Fluxo do botão **Jogar**:
1. Valida nome do jogador e instância.
2. `prepare(instance)`: resolve perfil (§7), garante Java (§8), baixa client jar, libraries, asset index e objetos (§6) — tudo com progresso.
3. `launch`: monta comando (§10), inicia processo, captura stdout/stderr em `logs/launcher-latest.log` da instância.
4. Se o processo sair com código ≠ 0 em menos de ~30s, UI mostra "O jogo fechou com erro" + botão "ver log".

`prepare` é idempotente: arquivos com sha1 correto não são baixados de novo. Se metadados estiverem em cache e a rede falhar, ainda tenta lançar (modo offline de rede).

## 6. Diretórios e arquivos

Raiz de dados:
- Linux: `$XDG_DATA_HOME/zlauncher` (fallback `~/.local/share/zlauncher`)
- Windows: `%APPDATA%\zlauncher`

```
<root>/
  settings.json              { "playerName": "...", "defaultMemoryMB": 4096 }
  meta/                      cache de JSONs baixados (manifest, version JSONs, profiles de loader, runtime manifests)
  libraries/                 layout maven: group/path/artifact/version/artifact-version[-classifier].jar
  versions/<mcver>/<mcver>.jar   client jar
  assets/indexes/<id>.json
  assets/objects/<hh>/<hash>
  runtimes/<component>/      Java por componente (ex.: java-runtime-epsilon)
  natives/<instance-id>/     diretório temporário de natives por execução
  instances/<instance-id>/
    instance.json
    minecraft/               gameDir: mods/, config/, saves/, resourcepacks/, shaderpacks/, options.txt...
    logs/launcher-latest.log
```

`instance-id`: slug do nome + sufixo curto aleatório (ex.: `survival-amigos-3f9a`). Nome exibido fica no `instance.json`.

`instance.json` (versão 1):
```json
{
  "formatVersion": 1,
  "name": "Survival com amigos",
  "minecraftVersion": "26.4",
  "loader": { "type": "fabric", "version": "0.20.1" },
  "memoryMB": 4096,
  "javaPathOverride": "",
  "extraJvmArgs": [],
  "createdAt": "2026-12-15T12:00:00Z",
  "lastPlayedAt": null
}
```
`loader.type` ∈ `vanilla | fabric | quilt`; para vanilla, `loader.version` = `""`.

Todas as escritas de JSON: escrever em arquivo temporário no mesmo diretório e `rename` (atômico) — evita corromper instância se o app fechar no meio.

## 7. Metadados e resolução de perfil

### 7.1 Mojang (verificado)
- Manifest: `https://piston-meta.mojang.com/mc/game/version_manifest_v2.json` → `latest.release`, `versions[]` com `{id, type, url, sha1, releaseTime}`.
- **Versionamento novo**: desde 2026 as versões são `26.1`, `26.2`, …, `26.4`. Não parsear como semver para ordenar; usar a **ordem do manifest** (mais nova primeiro). Lista de versões na UI = `type == "release"` e `releaseTime` ≥ releaseTime de `1.21`.
- Version JSON (url do manifest, validar sha1) tem: `id`, `mainClass`, `javaVersion {component, majorVersion}` (26.4 → `java-runtime-epsilon`, 25), `assetIndex {id, sha1, size, url}`, `downloads.client {sha1, size, url}`, `libraries[]`, `arguments {game[], jvm[]}`. `logging` pode ser `null` → ignorar logging no MVP.

### 7.2 Fabric (verificado)
- Versões de jogo suportadas: `GET https://meta.fabricmc.net/v2/versions/game` (`[{version, stable}]`).
- Loaders para um jogo: `GET https://meta.fabricmc.net/v2/versions/loader/{mc}` → `[{loader:{version, stable, ...}, ...}]`. Escolher o primeiro com `loader.stable == true` como padrão.
- Perfil: `GET https://meta.fabricmc.net/v2/versions/loader/{mc}/{loader}/profile/json` → `{id, inheritsFrom, mainClass, arguments{game[], jvm[]}, libraries[]}`. Libraries no formato `{name: "group:artifact:version", url: "<maven base>", sha1?, size?}` (Fabric atualmente inclui sha1/size).

### 7.3 Quilt (verificado, com ressalvas)
- `GET https://meta.quiltmc.org/v3/versions/loader/{mc}`, perfil em `.../v3/versions/loader/{mc}/{loader}/profile/json` (mesmo formato do Fabric).
- **Ressalvas observadas em 2026-12-15:**
  1. Quilt **não tem perfil para 26.4** (última release); retorna 404. Quilt atrasa em relação ao Fabric.
  2. A lista de loaders **não vem ordenada** (veio `0.20.0-beta.9` antes de `0.30.2`). Ordenar por comparação de versão (componentes numéricos; versão sem `-beta`/pré-release > com pré-release) e escolher a maior **estável** como padrão.
  3. Libraries do Quilt **não trazem sha1**. Baixar sem verificação de hash, mas checar `Content-Length`/tamanho > 0 e não re-baixar se já existir.
- Na UI de nova instância: se loader = Quilt, só listar versões do MC para as quais `/v3/versions/loader/{mc}` retorna lista não vazia; se nenhuma loader estável existir para a versão, mostrar "Quilt ainda não suporta esta versão".

### 7.4 Coordenada maven → caminho
`group:artifact:version[:classifier]` → `group com '.' trocado por '/'`/`artifact`/`version`/`artifact-version[-classifier].jar`. URL = `<maven base>` (garantir `/` final) + caminho.

### 7.5 Avaliação de `rules`
Usada em `libraries[]` e em entradas objeto de `arguments`.
- Sem `rules` → permitido.
- Com `rules` → começa **negado**; para cada regra em ordem, se ela "casa", resultado = `action == "allow"`. A última que casa vence.
- Regra casa se todos os campos presentes casam:
  - `os.name`: `linux` / `windows` / `osx` comparado ao OS atual (`osx` nunca casa).
  - `os.arch`: `x86` casa só em 32-bit → nunca casa no nosso escopo (x64).
  - `os.version`: regex sobre versão do OS — ignorar (tratar como casando).
  - `features`: casa se cada feature listada tem o valor dado no nosso mapa de features. No MVP todas as features são `false` (`is_demo_user`, `has_custom_resolution`, `has_quick_plays_support`, `is_quick_play_*`).
- Observação real: libs `...:natives-windows` e `...:natives-windows-arm64` ambas têm regra só `os.name == windows`. Filtrar adicionalmente: em x64, **descartar** libs cujo classifier termina em `-arm64` ou `-x86`. O mesmo para `natives-linux-arm64`, `natives-linux-arm32` se aparecerem.

### 7.6 Merge vanilla + loader → perfil resolvido
```
mainClass  = loader.mainClass (se houver) senão vanilla.mainClass
libraries  = loader.libraries ++ vanilla.libraries (após rules),
             dedupe por "group:artifact[:classifier]": a primeira ocorrência vence (loader ganha, ex.: ASM)
jvmArgs    = vanilla.arguments.jvm ++ loader.arguments.jvm
gameArgs   = vanilla.arguments.game ++ loader.arguments.game
javaVersion, assetIndex, client download = vanilla
```
Perfis Fabric/Quilt são **autocontidos**: só trazem libraries + mainClass + args; client jar, assets e Java vêm do vanilla. Em 26.x o jogo vem sem ofuscação, então o perfil Fabric **não** traz `intermediary` (verificado: só ASM, sponge-mixin, fabric-loader). Validar que `inheritsFrom == instance.minecraftVersion`; se não bater, erro. `${version_name}` = `id` do perfil do loader (ou id vanilla).

Cuidado: o Fabric tem um argumento JVM com espaços: `"-DFabricMcEmu= net.minecraft.client.main.Main "`. Cada string do array é **um único argumento** — nunca dividir por espaço.

## 8. Java gerenciado (verificado)

- Índice: `https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json`
- Chave de plataforma: Linux x64 → `linux`; Windows x64 → `windows-x64`.
- `all[platform][javaVersion.component]` → lista; usar `[0]`. Tem `manifest {sha1, size, url}` e `version.name`.
- Manifest do runtime: `files` = mapa `caminho relativo → entrada`:
  - `type: "directory"` → criar diretório.
  - `type: "file"` → baixar `downloads.raw.url`, verificar `downloads.raw.sha1`; se `executable: true`, `chmod 0755` (Linux). Ignorar `lzma` no MVP (raw sempre existe).
  - `type: "link"` → symlink para `target` (Linux). No Windows, links não devem aparecer; se aparecerem, copiar o alvo.
- Destino: `<root>/runtimes/<component>/`. Gravar `<root>/runtimes/<component>/.version` com `version.name` após sucesso; se o `version.name` do índice mudar, reinstalar.
- Executável: Linux `bin/java`; Windows `bin/javaw.exe` (sem janela de console).
- Se `javaPathOverride` estiver preenchido: rodar `<path> -version`, extrair major (primeiro número de `version "X..."` em stderr), e se < `javaVersion.majorVersion` mostrar erro claro e não lançar.

## 9. Downloads e verificações

**Downloads**
- Pool de 8 workers (`errgroup` com limite). Cada item: `{url, destPath, sha1?, size?}`.
- Pular se arquivo existe e (sha1 bate ou, sem sha1, tamanho > 0).
- Baixar em `destPath + ".part"`, calcular sha1 em streaming, `rename` ao final. Mismatch → apagar e retry.
- Retry: 3 tentativas com backoff (1s, 3s, 9s). Timeout por request de conexão ~15s; sem timeout total para arquivos grandes (usar timeout de inatividade).
- Progresso: evento `download:progress {done, total, bytesDone, bytesTotal, phase}` com `phase ∈ java | libraries | client | assets`, emitido no máximo a cada ~100ms.
- Assets: índice `assetIndex.url` → `assets/indexes/<id>.json`; para cada `objects[*].hash`: URL `https://resources.download.minecraft.net/<hash[0:2]>/<hash>`, destino `assets/objects/<hash[0:2]>/<hash>`. (~485 MB na primeira vez para 26.4.)

**Verificações com mensagem amigável** (texto em PT-BR, sem jargão; detalhe técnico vai para o log)
- Nome do jogador: 3–16 caracteres, `[A-Za-z0-9_]`. Erro inline.
- Espaço em disco: antes do primeiro `prepare`, se livre < 2 GB → aviso bloqueante "Pouco espaço em disco".
- Sem internet e sem cache: "Sem conexão. Na primeira vez é preciso internet para baixar o jogo."
- RAM: padrão = `clamp(totalRAM/4, 2048, 6144)` MB arredondado para 512. Slider avançado limitado a `totalRAM - 2048`.
- Jogo já rodando nesta instância: impedir segundo launch da mesma instância.
- Falha no jogo: "O jogo fechou com erro" + botão abrir log.

## 10. Lançamento

Comando: `<java> <jvmArgs...> <mainClass> <gameArgs...>`

- Verificado no JSON de 26.4: os game args incondicionais são só `--username --version --gameDir --assetsDir --assetIndex --uuid --accessToken --clientId --xuid --versionType`; `--demo`, `--width/--height` e `--quickPlay*` estão todos atrás de `features` (portanto desligados). JVM args usam `${natives_directory}/java`, `/jna`, `/lwjgl`, `/netty`.
- **Ainda não houve launch real.** Primeira tarefa do plano: spike que lança vanilla 26.4 offline no Linux com o comando montado a partir de `testdata/mojang-26.4.json`, para confirmar §10 antes do resto.
- Expandir cada entrada de `arguments.jvm/game`: string → 1 arg; objeto → se rules permitem, `value` (string ou array de strings).
- Substituir placeholders em cada arg:

| Placeholder | Valor |
|---|---|
| `${auth_player_name}` | nome do jogador |
| `${version_name}` | id do perfil resolvido (ex.: `fabric-loader-0.20.1-26.4` ou `26.4`) |
| `${game_directory}` | `instances/<id>/minecraft` (absoluto) |
| `${assets_root}` | `<root>/assets` |
| `${assets_index_name}` | `assetIndex.id` |
| `${auth_uuid}` | UUID offline (abaixo), com hífens |
| `${auth_access_token}` | `0` |
| `${clientid}` | `""` |
| `${auth_xuid}` | `""` |
| `${user_type}` | `legacy` |
| `${version_type}` | `release` |
| `${natives_directory}` | `<root>/natives/<instance-id>` (criar; limpar antes de cada launch) |
| `${launcher_name}` | `zlauncher` |
| `${launcher_version}` | versão do app |
| `${classpath}` | jars das libraries resolvidas + client jar no fim, juntados por `;` (Windows) ou `:` (Linux) |
| `${library_directory}` | `<root>/libraries` |
| `${classpath_separator}` | `;` ou `:` |
| desconhecido | string vazia + log de aviso |

  Nota: os JVM args de 26.4 usam subcaminhos como `${natives_directory}/lwjgl`; a substituição é textual, então funciona naturalmente. Natives novos vêm dentro dos jars de classifier `natives-*` no classpath — o LWJGL extrai sozinho; **não** extrair nada manualmente.
- Antes dos JVM args do perfil, adicionar `-Xms512m -Xmx<memoryMB>m` e depois os `extraJvmArgs` da instância.
- Entradas de `gameArgs` cujo valor após substituição fica vazio **junto com sua flag** (ex.: `--clientId ""`) podem ser mantidas — o jogo aceita. Não tentar ser esperto.
- Processo: `exec.Command`, `Dir = game_directory`. Windows: `SysProcAttr{HideWindow: true, CreationFlags: CREATE_NO_WINDOW}`. stdout+stderr → arquivo de log da instância. Atualizar `lastPlayedAt`.

**UUID offline** (compatível com Java `UUID.nameUUIDFromBytes`): `md5("OfflinePlayer:" + nome)`, depois `b[6] = b[6]&0x0f | 0x30`, `b[8] = b[8]&0x3f | 0x80`, formatar como UUID. Vetores de teste:
- `Steve` → `5627dd98-e6be-3c21-b8a8-e92344183641`
- `Notch` → `b50ad385-829d-3141-a216-7e7d7539ba7f`

## 11. Export / Import

**Export** (`<nome>.zip`, nome sanitizado):
```
zlauncher-instance.json     cópia do instance.json sem javaPathOverride; + "exportedBy": "zlauncher <versão>"
minecraft/mods/**
minecraft/config/**
minecraft/resourcepacks/**
minecraft/shaderpacks/**
minecraft/options.txt        (checkbox, padrão marcado)
minecraft/saves/**           (checkbox, padrão desmarcado)
```
- Caminhos no zip sempre com `/`, relativos. Nunca incluir `logs/`, `crash-reports/`, natives, caches.
- UI de export: diálogo com os checkboxes acima + escolher destino (diálogo nativo do Wails).

**Import**:
- Aceita `.zip` (diálogo de arquivo; arrastar-e-soltar é nice-to-have).
- Validar: existe `zlauncher-instance.json`, `formatVersion` suportado, loader suportado.
- **Segurança (obrigatório):** rejeitar entradas com caminho absoluto, `..`, ou que resolvam fora do diretório destino (zip slip); rejeitar symlinks; limitar tamanho total descompactado (ex.: 4 GB) e número de entradas.
- Criar nova instância com novo `instance-id` (nome; se já existir, sufixo " (2)"), copiar arquivos para `minecraft/`.
- `memoryMB` importado é limitado ao máximo da máquina atual.
- Não baixa nada no import; downloads acontecem no primeiro Jogar.

## 12. UI

Tela principal (iniciante vê só isto):
```
┌──────────────────────────────────────────────┐
│ zlauncher                 Jogador: [Steve__] │
├──────────────────────────────────────────────┤
│ ▸ Survival com amigos   26.4 · Fabric        │
│   Vanilla               26.4                 │
│                                              │
│ [+ Nova instância]  [Importar]               │
├──────────────────────────────────────────────┤
│ [████████████░░░░] Baixando assets 812/4210  │
│                          [   JOGAR   ]       │
└──────────────────────────────────────────────┘
```
- Primeiro uso: se `playerName` vazio, campo destacado; se não há instâncias, criar automaticamente "Minecraft <latest.release>" vanilla.
- Menu de contexto / botão "⋯" por instância: Editar, Duplicar, Exportar, Abrir pasta, Excluir (confirmação).
- Nova/editar instância: nome, versão (dropdown, padrão = última release), loader (Vanilla/Fabric/Quilt, padrão Vanilla), seção **Avançado** recolhida: versão do loader, memória, Java próprio, args JVM extras.
- Durante prepare: Jogar vira barra de progresso + Cancelar. Durante jogo: "Jogando…" (botão Forçar fechar no menu ⋯).

## 13. Testes mínimos

Fixtures reais (baixadas em 2026-12-15) já estão em `testdata/`: `mojang-26.4.json`, `fabric-0.20.1-26.4.json`, `quilt-0.30.2-26.1.json`.

- `profile`: avaliação de rules (tabela de casos: sem rules, allow os, disallow os, features, last-match-wins, filtro arm64); merge vanilla+fabric com dedupe; montagem de args com fixture de version JSON real de 26.4 e profile Fabric salvos em `testdata/`.
- `launch`: UUID offline (vetores acima); substituição de placeholders; arg com espaços preservado.
- `exportimport`: round-trip export→import; zip malicioso com `../evil` e caminho absoluto é rejeitado.
- `paths`: coordenada maven → caminho/URL.
- Teste manual por release: Linux e Windows, vanilla/Fabric/Quilt, primeira execução sem cache.

## 14. Decisões do designer (revisar)

Decididas no spec sem confirmação explícita do usuário:

- **Versões fixadas:** instância nunca atualiza MC nem loader sozinha. Trocar é só pelo Editar.
- **Import com loader que sumiu:** se o perfil `{mc}/{loader}` retornar 404, usar a última loader estável para aquela versão do MC, gravar no `instance.json` e mostrar aviso não bloqueante. Se a versão do MC não tiver nenhuma loader, erro claro.
- **Cache de metadados:** version JSONs, perfis de loader e manifests de runtime são imutáveis: cache para sempre (chave = URL/sha1). Manifest da Mojang, listas de versões/loaders do Fabric/Quilt e `all.json` do Java são buscados ao abrir o app e ao abrir "Nova instância", com fallback para o cache se a rede falhar. Sem TTL. Offline sem cache: a tela de nova instância mostra "Sem conexão".
- **Modelo de processo:** o jogo roda como processo filho com stdout/stderr apontando direto para o arquivo de log (o `*os.File` vai para o filho). Fechar o launcher **não** mata o jogo. O "já está rodando" é só em memória. Os natives são limpos no início de cada launch, não no fim. "Forçar fechar" = `Process.Kill`. Cancelar prepare = cancelar o `context` dos downloads e deixar os `.part`, que são sobrescritos depois.
- **Slug do instance-id e do nome do zip:** remover acentos (NFD, descartar marcas), minúsculas, tudo fora de `[a-z0-9]` vira `-`, colapsar `-`, cortar em 32 caracteres, fallback `instancia`. O id ganha sufixo de 4 caracteres hex aleatórios. Evita os nomes reservados do Windows por construção.
- **Distribuição:** Windows = `.exe` portátil único (sem instalador; WebView2 já vem no Win10/11). Linux = binário único em `.tar.gz` (pré-requisito: webkit2gtk, documentado no README). Os dados ficam sempre na raiz de dados do §6, nunca ao lado do exe.
- **Wails:** v3. Se algo do v3 bloquear de verdade, pode cair para o v2 sem consultar, mantendo o core intacto.

## 15. Decisões deixadas ao builder

- Estrutura interna exata dos pacotes e nomes de funções.
- Biblioteca de comparação de versão para Quilt (pode ser função própria simples).
- Estilo visual (simples, legível, modo escuro por padrão é aceitável).
- Como empacotar o Windows (build cross a partir do Linux vs. CI em runner Windows) — confirmar na doc do Wails v3.

## 16. Pós-MVP (registro, não implementar agora)

- Mods: aba "Mods" na instância (avançado): listar `mods/*.jar` (ler `fabric.mod.json`/`quilt.mod.json` para nome/versão), ativar/desativar (renomear para `.jar.disabled`), buscar e instalar do Modrinth (`api.modrinth.com/v2`, filtro `loaders` + `game_versions`), resolver dependências obrigatórias. Exige header `User-Agent` identificando o app.
- `.mrpack` import/export.
- Login Microsoft.
