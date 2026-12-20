# zlauncher — Mods, modpacks e `.mrpack`

Data: 2026-12-20. Complementa `2026-12-15-zlauncher-design.md` (§1, §2, §16).

Três fases. Cada uma entrega algo usável sozinha:
1. **Mods por instância** (§1–§8)
2. **Export/import `.mrpack`** (§9)
3. **Buscar modpacks no "Nova instância"** (§10)

## 1. Intenção

Instâncias Fabric ganham uma tela para buscar mods no Modrinth, instalar (com dependências), listar, ligar/desligar e remover. O autor e os amigos jogam juntos **num servidor com mods**. Como sempre, vale a régua do spec original: o iniciante nunca vê isso se não procurar, e a tela principal não muda.

Equilíbrio pedido pelo autor: **simples de usar e simples no código**.

## 2. Objetivos, não-objetivos, anti-objetivos

**Objetivos**
- Buscar mods no Modrinth, já filtrados pelo loader e pela versão do Minecraft da instância.
- Instalar com um clique, resolvendo dependências `required` (ex.: Fabric API).
- Listar os mods instalados com nome legível. Jars colocados à mão também aparecem.
- Ligar/desligar (`.jar` ↔ `.jar.disabled`) e remover.
- Funcionar offline: jogar nunca depende do Modrinth.

**Não-objetivos (agora)**
- Atualização de mods, automática ou manual. Fica para depois, porque o servidor exige versões iguais entre os jogadores.
- Resource packs e shaders pelo Modrinth, CurseForge. (Modpacks e `.mrpack` entram nas fases 2 e 3.)
- Escolher uma versão específica de um mod.
- Mods em instâncias Vanilla.

**Anti-objetivos (falha mesmo que funcione)**
- Qualquer elemento novo na tela principal.
- Precisar de internet para jogar ou para abrir a tela de mods.
- Estado do launcher que sai de sincronia com a pasta `mods/`.

## 3. Decisões já tomadas

- **A versão do Minecraft e o tipo de loader são fixos depois da criação** (já implementado: `UpdateInstance` ignora esses campos, e o modal de edição só os exibe). Por isso, o filtro do Modrinth de uma instância nunca muda, e não existe "migrar mods de versão".
- A versão do Fabric Loader continua editável na área "Avançado" do modal de edição.
- Copiar mundo entre instâncias já existe (`CopyWorld`); não faz parte deste trabalho.

## 4. Abordagens consideradas

| | Abordagem | Escolhida? |
|---|---|---|
| **A** | A pasta `mods/` é a única fonte da verdade. Os jars são identificados pelo sha1 via API de hashes do Modrinth. Não há manifest. | **Sim** |
| B | Pasta + `mods.json` na instância, guardando projeto e versão. | Não: o arquivo sai de sincronia quando o jar é apagado ou copiado à mão, dá mais código e o export precisaria levá-lo. |
| C | Sem busca: só lista + liga/desliga + "abrir pasta". | Não: o amigo iniciante teria que achar a versão certa no site. |

Escolhida **A** porque tem menos código e menos estado. Export/import não mudam, já que os jars vão no zip (`minecraft/mods/**`).

## 5. Comportamento

### 5.1 Onde fica
- Novo item **"Mods…"** no menu `⋯` da instância, visível só quando `loaderType === "fabric"`. Abre um `ModsModal` no padrão do `ExportModal` e do `CopyWorldModal` (backdrop, Esc fecha).
- O modal tem duas áreas: **Instalados** (lista) e **Buscar** (campo + resultados). Pode ser em abas ou empilhado; fica a critério do builder, contanto que caiba no tamanho de modal atual com rolagem.

### 5.2 Instalados
- Varre `minecraft/mods/` atrás de `*.jar` e `*.jar.disabled`. Ignora o resto.
- Calcula o sha1 de cada arquivo e consulta o Modrinth num único `POST /v2/version_files` (`{"hashes": [...], "algorithm": "sha1"}`), que devolve hash → versão. Para nome e ícone, busca os projetos em lote com `GET /v2/projects?ids=[...]`.
- Cada linha mostra: ícone (se houver), nome do projeto (ou o nome do arquivo, quando não identificado ou offline), versão do mod (`version_number`), toggle ligado/desligado e botão remover.
- **Cache**: a resposta por hash (project_id, título, ícone, version_number) é gravada em `data/meta/modrinth/<sha1>.json`. Ao listar, usa o cache primeiro e só consulta o Modrinth para os hashes que faltam. Offline ou com erro de rede, mostra o que estiver em cache, senão o nome do arquivo, **sem mensagem de erro**. O cache pode ser apagado a qualquer momento sem perder nada.
- **Timeout curto na listagem**: a consulta de hashes que faltam no cache usa timeout de ~3 s (não os 30 s do resto). Offline, a lista aparece quase na hora com nomes de arquivo. A listagem é uma chamada só, sem eventos.
- **Toggle**: renomeia `x.jar` ↔ `x.jar.disabled`. Se o nome de destino já existir, retorna erro.
- **Remover**: apaga o arquivo, com confirmação simples no frontend ("Remover <nome>?").
- Com a instância aberta (rodando), toggle, remover e instalar ficam bloqueados no backend com a mensagem "Feche o jogo para alterar os mods". O Fabric lê os mods só na inicialização, e no Windows o jar fica travado.

### 5.3 Buscar e instalar
- Busca: `GET /v2/search?query=<texto>&facets=[["project_type:mod"],["categories:fabric"],["versions:<mcVersion>"]]&limit=20`. Cada resultado mostra ícone, título, descrição curta, downloads e um botão **Instalar** (ou "Instalado", se o `project_id` já estiver na lista de instalados).
- Debounce de ~300 ms no campo; busca vazia não chama nada.
- **Instalar um projeto**:
  1. `GET /v2/project/<id>/version?loaders=["fabric"]&game_versions=["<mcVersion>"]&include_changelog=false`.
  2. Escolhe a versão `release` mais recente (`date_published`). Se não houver nenhuma, a mais recente de qualquer tipo. Se a lista vier vazia: erro "Esse mod não tem versão para Minecraft <mcVersion>".
  3. Arquivo = o `primary: true`, senão o primeiro.
  4. Para cada dependência `required` com `project_id`: se o projeto já estiver instalado e ligado, pula. Se estiver instalado mas desligado (`.jar.disabled`), religa (renomeia) em vez de baixar. Senão, resolve recursivamente pelos passos 1–3. Usar um conjunto de visitados para evitar ciclos. Dependência com `version_id` fixo: usar `GET /v2/version/<id>` no lugar do passo 1–2. Ignorar `optional`, `incompatible` e `embedded`.
  5. Baixa tudo de uma vez com o `download.Downloader` existente (`Item{URL, Dest: mods/<filename>, SHA1, Size}`), que já verifica o sha1 e grava via `.part`.
  6. Se alguma dependência obrigatória não tiver versão compatível, aborta **antes** de baixar qualquer coisa, com erro "Dependência <nome> não tem versão para Minecraft <mcVersion>".
- O frontend mostra "Instalando…" no botão; ao terminar, recarrega a lista de instalados. Progresso fino não é necessário (são poucos arquivos pequenos).

### 5.4 Rede
- Todas as chamadas ao Modrinth enviam `User-Agent: zlauncher/<launcherVersion>`, exigência da API. **Não incluir dados pessoais** (e-mail, nome do usuário).
- Base URL configurável no client (para testes com `httptest`), com padrão `https://api.modrinth.com/v2`.
- Timeouts no estilo do `meta.Client` (~30 s por request).
- Erros de rede na busca e na instalação viram mensagem amigável ("Sem conexão com o Modrinth"). Nunca mostrar stacktrace ou JSON cru.

### 5.5 Limites aceitos nesta versão
- Um jar que o Modrinth não identifica (colocado à mão, de fora do Modrinth) não conta como instalado. Se ele for, por exemplo, a Fabric API, instalar um mod que depende dela baixa uma segunda cópia, e o Fabric recusa iniciar com IDs duplicados. Aceito: mods instalados pelo launcher sempre são identificados (e a instalação exige internet, então o hash é consultado). Ler o `fabric.mod.json` de dentro do jar fica para depois, se isso incomodar.
- Na busca, um mod instalado mas desligado aparece como "Instalado (desligado)".
- **Sincronizar com o servidor = compartilhar o export da instância.** Instalar sempre pega a release mais recente, então dois amigos que instalam em semanas diferentes podem ficar com versões distintas. O caminho é um montar a instância, exportar o `.zip` e os outros importarem.
- Instalar, ligar/desligar e remover também ficam bloqueados enquanto a instância estiver em preparação (não só rodando).

## 6. Estrutura proposta (o builder pode ajustar)

- `internal/modrinth/`: client HTTP fino (search, project versions, version, version_files, projects) e tipos mínimos. Só os campos usados.
- `internal/mods/`: lógica sobre a pasta (listar, sha1, toggle, remover), cache por sha1, resolução de dependências e montagem dos `download.Item`.
- `internal/app/`: métodos expostos ao frontend, por exemplo `ListMods(id)`, `SearchMods(id, query)`, `InstallMod(id, projectID)`, `SetModEnabled(id, file, enabled)`, `RemoveMod(id, file)`. Validação de `file` na fronteira: só o nome base, sem separadores, terminando em `.jar` ou `.jar.disabled`, existente em `mods/`.
- `frontend/src/lib/ModsModal.svelte` + item de menu no `App.svelte`.
- Bindings regenerados com `go run github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings -ts -f "-tags gtk3" ./...`.

## 7. Testes

- `internal/modrinth`: `httptest.Server` com respostas gravadas; verificar query/facets e `User-Agent`.
- `internal/mods`: listar (jar, disabled, lixo ignorado), toggle e conflito de nome, remover com validação de nome, cache (hit sem rede), resolução de dependências (dep já instalada pulada, ciclo, dep sem versão aborta antes de baixar).
- `make check` verde (svelte-check, gofmt, vet, `go test -race`, cross-build Windows).

## 8. Deixado para o builder

- Layout interno do modal (abas ou seções), textos exatos além dos citados, ícone placeholder.
- Formato exato dos tipos expostos ao frontend.
- Se a busca mostra paginação ("carregar mais"): opcional; 20 resultados bastam.

---

## 9. Fase 2: export/import `.mrpack`

### 9.1 Por quê
O export completo (`.zip` com os jars) passa fácil de 100 MB. Um `.mrpack` leva só a "receita" (cada mod com hash e URL) mais as configs: fica em KB e cabe no Discord. Ele também fixa a versão exata de cada mod, então todo mundo que importa fica idêntico ao servidor, e esse é o jeito combinado de sincronizar (§5.5). É o formato padrão do Modrinth; o Prism e o app do Modrinth leem.

### 9.2 Formato (verificado em 2026-12-20 em support.modrinth.com, artigo "Modrinth Modpack Format (.mrpack)")
Zip com `modrinth.index.json` (UTF-8) na raiz:
```json
{
  "formatVersion": 1,
  "game": "minecraft",
  "versionId": "2026-12-20T15-04-05",
  "name": "Survival com amigos",
  "files": [
    {
      "path": "mods/sodium-fabric-0.6.jar",
      "hashes": { "sha1": "…", "sha512": "…" },
      "downloads": ["https://cdn.modrinth.com/data/…/sodium-fabric-0.6.jar"],
      "fileSize": 1097270
    }
  ],
  "dependencies": { "minecraft": "26.4", "fabric-loader": "0.20.1" }
}
```
- `files[].path` é relativo à pasta do jogo (o nosso `minecraft/`). `hashes` DEVE ter sha1 e sha512. `env` é opcional (`client`/`server`: `required|optional|unsupported`).
- Pastas opcionais no zip: `overrides/` (copiada para a pasta do jogo), depois `client-overrides/` por cima. `server-overrides/` é para servidor e é ignorada.
- `dependencies` pode conter `minecraft`, `fabric-loader`, `forge`, `neoforge`, `quilt-loader` e IDs futuros.

### 9.3 Export
- O diálogo de exportar ganha uma escolha no topo:
  - **Completo (.zip)**: o comportamento atual, sem mudança.
  - **Modpack (.mrpack)**: "Leve. Os mods são baixados ao importar." Mantém o checkbox de `options.txt`; o de mundos some, porque mundos nunca vão no `.mrpack`.
- O diálogo nativo de salvar usa a extensão e o filtro `.mrpack` nesse modo.
- Montagem:
  - Jars **ligados** em `mods/` são identificados por sha1 (mesma consulta e cache da fase 1). Os identificados viram entradas em `files`, com `downloads` = URL do arquivo no Modrinth e sha1/sha512/fileSize calculados localmente.
  - Jars não identificados e jars `.jar.disabled` vão como estão em `overrides/mods/`. Assim o pack nunca perde mod, só fica maior.
  - `overrides/config/**` sempre; `overrides/options.txt` se marcado. Resource packs, shader packs e mundos ficam de fora (escolha do autor: o modpack leva mods + configs).
  - `dependencies`: `minecraft` + `fabric-loader` (instância Vanilla: só `minecraft`).
  - `name` = nome da instância; `versionId` = data/hora do export.
- Sem internet não dá para identificar os mods: erro "Exportar como modpack precisa de internet. Use o export completo." O export completo continua funcionando offline.

### 9.4 Import
- O botão **Importar** e o diálogo nativo passam a aceitar `*.zip` e `*.mrpack`. O tipo é decidido pelo conteúdo: tem `modrinth.index.json` → `.mrpack`; tem `zlauncher-instance.json` → fluxo atual. Nada é perguntado ao usuário.
- Validação (antes de baixar ou criar qualquer coisa):
  - `formatVersion == 1` e `game == "minecraft"`.
  - `dependencies` só pode ter `minecraft` (obrigatório) e, opcionalmente, `fabric-loader`. Qualquer outro ID → erro "Este modpack usa <loader>, que o zlauncher não suporta." Versão do Minecraft abaixo de 1.21 → o mesmo erro amigável usado hoje para versões não suportadas.
  - Cada `files[].path`: relativo, sem `..`, sem começar com `/`, `\` ou letra de drive, e precisa cair dentro da pasta do jogo depois de resolvido (reusar a lógica de `validateEntryName`/`isWithinDir` de `internal/exportimport`).
  - Cada URL em `downloads`: `https://` num destes domínios: `cdn.modrinth.com`, `github.com`, `raw.githubusercontent.com`, `gitlab.com`. Usa a primeira URL válida; se nenhuma for, erro.
  - Arquivos com `env.client == "unsupported"` são pulados. `optional` é instalado (sem diálogo de escolha; decisão do autor pela simplicidade).
- Execução:
  1. Cria a instância (`name` do pack, com `UniqueName`; loader Fabric com a versão do `fabric-loader`, ou Vanilla).
  2. Baixa `files` com o `download.Downloader` existente (verifica sha1; sha512 não é verificado).
  3. Extrai `overrides/` e depois `client-overrides/` na pasta do jogo, com as mesmas proteções de caminho e limite de tamanho do import atual.
  4. Qualquer falha → apaga a instância criada. Nada fica pela metade.
- **Progresso**: packs podem ter centenas de MB. O import emite o mesmo evento `prepare:progress` usado no Jogar (com o id da instância nova e uma fase nova `"mods"`), e o frontend mostra a barra de progresso existente. Cancelar é desejável, mas fica a critério do builder.

## 10. Fase 3: buscar modpacks no "Nova instância"

- O seletor Vanilla/Fabric do modal "Nova instância" ganha uma terceira opção: **Modpack**. Ela troca os campos de versão por um campo de busca com resultados (ícone, título, descrição, downloads), no mesmo estilo da busca de mods da fase 1.
- Busca: `GET /v2/search?query=…&facets=[["project_type:modpack"],["categories:fabric"]]&limit=20`.
- Ao escolher um pack:
  1. `GET /v2/project/<id>/version?loaders=["fabric"]&include_changelog=false`.
  2. Escolhe a `release` mais recente cujo `game_versions` contenha alguma versão ≥ 1.21; se não houver release, a mais recente nessas condições. Se nenhuma servir: "Este modpack não tem versão compatível com o zlauncher."
  3. Baixa o arquivo `primary` (o `.mrpack`) para um arquivo temporário dentro de `data/`, roda o import da fase 2 e apaga o temporário (sempre, inclusive em erro).
- O nome digitado no campo "Nome", se houver, substitui o nome do pack.
- Mesmo progresso da fase 2. A tela principal continua igual.

## 11. Testes das fases 2 e 3

- Export: instância com um jar identificado (servidor `httptest` respondendo a consulta de hashes), um não identificado e um `.jar.disabled` → `files` tem só o identificado; os outros dois estão em `overrides/mods/`; `config/` está em `overrides/`; sha1/sha512/fileSize corretos.
- Import: pack válido cria a instância e baixa os arquivos; `path` com `..`, absoluto ou com drive é rejeitado; domínio fora da lista é rejeitado; loader `forge` é rejeitado; `env.client: unsupported` é pulado; `client-overrides` sobrescreve `overrides`; falha de download apaga a instância.
- Round-trip: exportar `.mrpack` e importar de volta produz a mesma lista de mods e as mesmas configs.
- Fase 3: escolha de versão (release ≥ 1.21 preferida, fallback, nenhuma → erro) e remoção do temporário em erro.
