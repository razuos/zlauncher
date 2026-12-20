<script lang="ts">
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import * as AppEvents from "../../bindings/events/index.js";
  import * as AppService from "../../bindings/zlauncher/internal/app/app.js";
  import {
    InstanceRequest,
    type InstanceView,
    type SystemInfo,
  } from "../../bindings/zlauncher/internal/app/models.js";
  import type { LoaderVersion } from "../../bindings/zlauncher/internal/meta/models.js";
  import type { SearchHit } from "../../bindings/zlauncher/internal/modrinth/models.js";
  import { getLocale, t } from "./i18n.svelte";

  interface Props {
    mode: "create" | "edit";
    instance?: InstanceView | null;
    systemInfo: SystemInfo;
    onclose: () => void;
    onsaved: (saved: InstanceView) => void;
  }

  let { mode, instance = null, systemInfo, onclose, onsaved }: Props = $props();

  const maxMem = $derived(Math.max(2048, systemInfo.maxMemoryMB || 4096));

  let name = $state("");
  let loaderType = $state<"vanilla" | "fabric">("vanilla");
  let mcVersion = $state("");
  let loaderVersion = $state("");
  let memoryMB = $state(4096);
  let extraJvmText = $state("");
  let showAdvanced = $state(false);

  let mcVersions = $state<string[]>([]);
  let loaderVersions = $state<LoaderVersion[]>([]);
  let loadingMc = $state(false);
  let loadingLoaders = $state(false);
  let saving = $state(false);
  let errorMsg = $state("");

  let modpack = $state(false);
  let query = $state("");
  let hits = $state<SearchHit[]>([]);
  let searching = $state(false);
  let searchSeq = 0;
  let selected = $state<SearchHit | null>(null);
  let progress = $state<{ done: number; total: number } | null>(null);
  let stopProgress: (() => void) | null = null;
  const installLabel = $derived(
    progress && progress.total > 0
      ? t("Instalando… {done}/{total}", { done: progress.done, total: progress.total })
      : t("Instalando…"),
  );

  let mcReqSeq = 0;
  let loaderReqSeq = 0;

  function clampMemory(val: number): number {
    const clamped = Math.min(Math.max(val, 2048), maxMem);
    return Math.round(clamped / 512) * 512;
  }

  function errorText(err: unknown): string {
    if (err instanceof Error) return err.message;
    if (typeof err === "string") return err;
    return t("Ocorreu um erro inesperado.");
  }

  async function loadMinecraftVersions(loader: "vanilla" | "fabric", preserveCurrent: boolean) {
    const seq = ++mcReqSeq;
    loadingMc = true;
    errorMsg = "";
    try {
      const list = await AppService.ListMinecraftVersions(loader);
      if (seq !== mcReqSeq) return;
      const items = [...list];
      if (preserveCurrent && mcVersion && !items.includes(mcVersion)) {
        items.unshift(mcVersion);
      }
      mcVersions = items;
      if (!mcVersion || !items.includes(mcVersion)) {
        mcVersion = items[0] ?? "";
      }
      if (loader === "fabric" && mcVersion) {
        await loadFabricLoaders(mcVersion, preserveCurrent);
      } else {
        loaderVersions = [];
        loaderVersion = "";
      }
    } catch (err) {
      if (seq !== mcReqSeq) return;
      errorMsg = errorText(err);
      if (preserveCurrent && mcVersion) {
        mcVersions = [mcVersion];
      } else {
        mcVersions = [];
      }
    } finally {
      if (seq === mcReqSeq) {
        loadingMc = false;
      }
    }
  }

  async function loadFabricLoaders(mc: string, preserveCurrent: boolean) {
    const seq = ++loaderReqSeq;
    loadingLoaders = true;
    try {
      const list = await AppService.ListLoaderVersions(mc);
      if (seq !== loaderReqSeq) return;
      loaderVersions = list;
      if (preserveCurrent && loaderVersion && list.some((lv) => lv.version === loaderVersion)) {
        return;
      }
      const firstStable = list.find((lv) => lv.stable);
      loaderVersion = firstStable?.version ?? list[0]?.version ?? "";
    } catch (err) {
      if (seq !== loaderReqSeq) return;
      loaderVersions = [];
      if (!preserveCurrent) {
        loaderVersion = "";
      }
      errorMsg = errorText(err);
    } finally {
      if (seq === loaderReqSeq) {
        loadingLoaders = false;
      }
    }
  }

  onMount(() => {
    if (mode === "edit" && instance) {
      name = instance.name;
      loaderType = instance.loaderType === "fabric" ? "fabric" : "vanilla";
      mcVersion = instance.minecraftVersion;
      loaderVersion = instance.loaderVersion;
      memoryMB = clampMemory(instance.memoryMB || systemInfo.defaultMemoryMB || 4096);
      extraJvmText = (instance.extraJvmArgs ?? []).join("\n");
      // Version and loader type are fixed after creation; only the Fabric loader version is editable.
      if (loaderType === "fabric") void loadFabricLoaders(mcVersion, true);
    } else {
      name = "";
      loaderType = "vanilla";
      mcVersion = "";
      loaderVersion = "";
      memoryMB = clampMemory(systemInfo.defaultMemoryMB || 4096);
      extraJvmText = "";
      void loadMinecraftVersions("vanilla", false);
    }
    return () => stopProgress?.();
  });

  function selectLoader(next: "vanilla" | "fabric" | "modpack") {
    if (next === "modpack") {
      modpack = true;
      return;
    }
    const changed = modpack || loaderType !== next;
    modpack = false;
    if (!changed) return;
    loaderType = next;
    void loadMinecraftVersions(next, mode === "edit");
  }

  async function runSearch(q: string) {
    const seq = ++searchSeq;
    if (!q) {
      hits = [];
      searching = false;
      return;
    }
    errorMsg = "";
    searching = true;
    try {
      const res = await AppService.SearchModpacks(q);
      if (seq !== searchSeq) return;
      hits = res;
    } catch (err) {
      if (seq !== searchSeq) return;
      hits = [];
      errorMsg = errorText(err);
    } finally {
      if (seq === searchSeq) searching = false;
    }
  }

  // Debounce: each keystroke cancels the pending search through the effect cleanup.
  $effect(() => {
    if (!modpack) return;
    const q = query.trim();
    const timer = setTimeout(() => void runSearch(q), 300);
    return () => clearTimeout(timer);
  });

  // Progress is subscribed only while an install runs.
  async function installModpack() {
    if (!selected) return;
    errorMsg = "";
    saving = true;
    stopProgress = Events.On(AppEvents.ImportProgress, (ev: { data?: { done: number; total: number } }) => {
      if (ev.data) progress = ev.data;
    });
    try {
      const saved = await AppService.InstallModpack(selected.project_id, name.trim());
      onsaved(saved);
    } catch (err) {
      errorMsg = errorText(err);
    } finally {
      stopProgress?.();
      stopProgress = null;
      progress = null;
      saving = false;
    }
  }

  function handleMcChange(e: Event) {
    mcVersion = (e.currentTarget as HTMLSelectElement).value;
    if (loaderType === "fabric" && mcVersion) {
      void loadFabricLoaders(mcVersion, false);
    }
  }

  async function handleSubmit(e: Event) {
    e.preventDefault();
    errorMsg = "";
    if (modpack) {
      await installModpack();
      return;
    }
    const trimmedName = name.trim();
    if (!trimmedName) {
      errorMsg = t("Informe um nome para a instância.");
      return;
    }
    if (!mcVersion) {
      errorMsg = t("Selecione uma versão do Minecraft.");
      return;
    }

    const extraJvmArgs = extraJvmText
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter((line) => line.length > 0);

    const req = new InstanceRequest({
      name: trimmedName,
      minecraftVersion: mcVersion,
      loaderType,
      loaderVersion: loaderType === "fabric" ? loaderVersion : "",
      memoryMB,
      extraJvmArgs,
    });

    saving = true;
    try {
      const saved =
        mode === "edit" && instance
          ? await AppService.UpdateInstance(instance.id, req)
          : await AppService.CreateInstance(req);
      onsaved(saved);
    } catch (err) {
      errorMsg = errorText(err);
    } finally {
      saving = false;
    }
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === "Escape" && !saving) {
      onclose();
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<div
  class="modal-backdrop"
  role="presentation"
  onclick={(e) => {
    if (e.target === e.currentTarget && !saving) onclose();
  }}
>
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="instance-modal-title">
    <h2 id="instance-modal-title">
      {mode === "edit" ? t("Editar instância") : t("Nova instância")}
    </h2>

    <form onsubmit={handleSubmit}>
      <div class="field">
        <label for="inst-name">{t("Nome")}</label>
        <input
          id="inst-name"
          type="text"
          bind:value={name}
          placeholder={modpack ? t("Vazio: usa o nome do modpack") : t("Ex.: Survival com amigos")}
          autocomplete="off"
          required={!modpack}
        />
      </div>

      {#if mode === "edit"}
      <div class="field">
        <span class="field-label">{t("Versão")}</span>
        <p class="fixed-value">
          {loaderType === "fabric" ? "Fabric" : "Vanilla"} {mcVersion}
        </p>
        <p class="fixed-hint">{t("A versão não pode ser alterada depois de criar a instância.")}</p>
      </div>
      {:else}
      <div class="field">
        <span class="field-label">Loader</span>
        <div class="segmented" role="group" aria-label="Loader">
          <button
            type="button"
            class:active={!modpack && loaderType === "vanilla"}
            onclick={() => selectLoader("vanilla")}
          >
            Vanilla
          </button>
          <button
            type="button"
            class:active={!modpack && loaderType === "fabric"}
            onclick={() => selectLoader("fabric")}
          >
            Fabric
          </button>
          <button type="button" class:active={modpack} onclick={() => selectLoader("modpack")}>
            Modpack
          </button>
        </div>
      </div>

      {#if modpack}
      <div class="field">
        <label for="inst-modpack-query">{t("Buscar modpack no Modrinth")}</label>
        <input
          id="inst-modpack-query"
          type="search"
          placeholder={t("Nome do modpack")}
          bind:value={query}
          disabled={saving}
        />
      </div>

      {#if searching}
        <p class="hint">{t("Buscando…")}</p>
      {:else if query.trim() && hits.length === 0}
        <p class="hint">{t("Nenhum resultado.")}</p>
      {:else}
        <ul class="results">
          {#each hits as hit (hit.project_id)}
            <li>
              <button
                type="button"
                class="result"
                class:selected={selected?.project_id === hit.project_id}
                disabled={saving}
                onclick={() => (selected = hit)}
              >
                {#if hit.icon_url}
                  <img class="icon" src={hit.icon_url} alt="" />
                {:else}
                  <span class="icon icon-empty" aria-hidden="true"></span>
                {/if}
                <span class="info">
                  <span class="title">{hit.title}</span>
                  <span class="desc">{hit.description}</span>
                  <span class="sub">{t("{count} downloads", { count: hit.downloads.toLocaleString(getLocale()) })}</span>
                </span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      {:else}
      <div class="field">
        <label for="inst-mc">{t("Versão")}</label>
        <select
          id="inst-mc"
          value={mcVersion}
          onchange={handleMcChange}
          disabled={loadingMc || mcVersions.length === 0}
        >
          {#if loadingMc}
            <option value="">{t("Carregando versões…")}</option>
          {:else if mcVersions.length === 0}
            <option value="">{t("Nenhuma versão disponível")}</option>
          {:else}
            {#each mcVersions as ver}
              <option value={ver}>{ver}</option>
            {/each}
          {/if}
        </select>
      </div>
      {/if}
      {/if}

      {#if !modpack}
      <div class="advanced-section">
        <button
          type="button"
          class="advanced-toggle"
          onclick={() => (showAdvanced = !showAdvanced)}
          aria-expanded={showAdvanced}
        >
          <span class="chevron">{showAdvanced ? "▾" : "▸"}</span>
          <span>{t("Avançado")}</span>
        </button>

        {#if showAdvanced}
          <div class="advanced-body">
            {#if loaderType === "fabric"}
              <div class="field">
                <label for="inst-loader-ver">{t("Versão do loader (Fabric)")}</label>
                <select
                  id="inst-loader-ver"
                  bind:value={loaderVersion}
                  disabled={loadingLoaders || loaderVersions.length === 0}
                >
                  {#if loadingLoaders}
                    <option value="">{t("Carregando…")}</option>
                  {:else if loaderVersions.length === 0}
                    <option value="">{t("Padrão estável")}</option>
                  {:else}
                    {#each loaderVersions as lv}
                      <option value={lv.version}>
                        {lv.version}{lv.stable ? "" : " (beta)"}
                      </option>
                    {/each}
                  {/if}
                </select>
              </div>
            {/if}

            <div class="field">
              <div class="slider-header">
                <label for="inst-mem">{t("Memória")}</label>
                <span class="mem-value">
                  {memoryMB} MB ({(memoryMB / 1024).toFixed(1)} GB)
                </span>
              </div>
              <input
                id="inst-mem"
                type="range"
                min="2048"
                max={maxMem}
                step="512"
                bind:value={memoryMB}
              />
              <div class="slider-bounds">
                <span>2 GB</span>
                <span>{(maxMem / 1024).toFixed(1)} GB</span>
              </div>
            </div>

            <div class="field">
              <label for="inst-jvm">{t("Argumentos JVM extras (um por linha)")}</label>
              <textarea
                id="inst-jvm"
                rows="3"
                bind:value={extraJvmText}
                placeholder="-XX:+UseG1GC"
              ></textarea>
            </div>
          </div>
        {/if}
      </div>
      {/if}

      {#if errorMsg}
        <p class="inline-error">{errorMsg}</p>
      {/if}

      <div class="modal-actions">
        <button type="button" class="btn" onclick={onclose} disabled={saving}>
          {t("Cancelar")}
        </button>
        <button
          type="submit"
          class="btn btn-primary"
          disabled={saving || (modpack ? !selected : loadingMc || !mcVersion)}
        >
          {#if saving}
            {modpack ? installLabel : t("Salvando…")}
          {:else if mode === "edit"}
            {t("Salvar")}
          {:else}
            {modpack ? t("Instalar") : t("Criar")}
          {/if}
        </button>
      </div>
    </form>
  </div>
</div>

<style>
  .field-label {
    font-size: 12px;
    color: var(--text-muted);
    font-weight: 500;
  }

  .fixed-value {
    margin: 2px 0 0;
    font-size: 14px;
  }

  .fixed-hint {
    margin: 2px 0 0;
    font-size: 12px;
    color: var(--text-muted);
  }

  .segmented {
    display: grid;
    grid-template-columns: 1fr 1fr 1fr;
    gap: 6px;
  }

  .segmented button {
    padding: 7px 10px;
    border-radius: 6px;
    border: 1px solid var(--border);
    background: var(--bg);
    color: var(--text-muted);
    font-weight: 500;
    transition: background 0.12s ease, border-color 0.12s ease, color 0.12s ease;
  }

  .segmented button.active {
    background: var(--surface-active);
    border-color: var(--accent);
    color: var(--text);
  }

  .advanced-section {
    margin-top: 8px;
    border-top: 1px solid var(--border);
    padding-top: 10px;
  }

  .advanced-toggle {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    background: none;
    border: none;
    padding: 4px 0;
    color: var(--text-muted);
    font-size: 13px;
    font-weight: 500;
  }

  .advanced-toggle:hover {
    color: var(--text);
  }

  .chevron {
    width: 12px;
    text-align: center;
  }

  .advanced-body {
    margin-top: 10px;
  }

  .slider-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }

  .mem-value {
    font-size: 12px;
    color: var(--text);
    font-variant-numeric: tabular-nums;
  }

  input[type="range"] {
    width: 100%;
    accent-color: var(--accent);
    margin: 4px 0 2px;
  }

  .slider-bounds {
    display: flex;
    justify-content: space-between;
    font-size: 11px;
    color: var(--text-muted);
  }

  .hint {
    margin: 8px 0 0;
    font-size: 13px;
    color: var(--text-muted);
  }

  .results {
    margin: 8px 0 0;
    padding: 0;
    list-style: none;
    max-height: 240px;
    overflow-y: auto;
  }

  .result {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 8px;
    border: 1px solid transparent;
    border-radius: 6px;
    background: none;
    color: var(--text);
    text-align: left;
  }

  .result:hover:not(:disabled) {
    background: var(--surface-active);
  }

  .result.selected {
    border-color: var(--accent);
  }

  .icon {
    flex: 0 0 auto;
    width: 36px;
    height: 36px;
    border-radius: 6px;
    object-fit: cover;
  }

  .icon-empty {
    display: block;
    background: var(--surface-active);
  }

  .info {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .title {
    font-size: 13px;
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .desc {
    font-size: 12px;
    color: var(--text-muted);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .sub {
    font-size: 11px;
    color: var(--text-muted);
  }

  textarea {
    resize: vertical;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 12px;
  }
</style>
