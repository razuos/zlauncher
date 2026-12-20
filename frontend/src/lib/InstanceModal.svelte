<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../bindings/zlauncher/internal/app/app.js";
  import {
    InstanceRequest,
    type InstanceView,
    type SystemInfo,
  } from "../../bindings/zlauncher/internal/app/models.js";
  import type { LoaderVersion } from "../../bindings/zlauncher/internal/meta/models.js";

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

  let mcReqSeq = 0;
  let loaderReqSeq = 0;

  function clampMemory(val: number): number {
    const clamped = Math.min(Math.max(val, 2048), maxMem);
    return Math.round(clamped / 512) * 512;
  }

  function errorText(err: unknown): string {
    if (err instanceof Error) return err.message;
    if (typeof err === "string") return err;
    return "Ocorreu um erro inesperado.";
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
  });

  function selectLoader(next: "vanilla" | "fabric") {
    if (loaderType === next) return;
    loaderType = next;
    void loadMinecraftVersions(next, mode === "edit");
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
    const trimmedName = name.trim();
    if (!trimmedName) {
      errorMsg = "Informe um nome para a instância.";
      return;
    }
    if (!mcVersion) {
      errorMsg = "Selecione uma versão do Minecraft.";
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
      {mode === "edit" ? "Editar instância" : "Nova instância"}
    </h2>

    <form onsubmit={handleSubmit}>
      <div class="field">
        <label for="inst-name">Nome</label>
        <input
          id="inst-name"
          type="text"
          bind:value={name}
          placeholder="Ex.: Survival com amigos"
          autocomplete="off"
          required
        />
      </div>

      {#if mode === "edit"}
      <div class="field">
        <span class="field-label">Versão</span>
        <p class="fixed-value">
          {loaderType === "fabric" ? "Fabric" : "Vanilla"} {mcVersion}
        </p>
        <p class="fixed-hint">A versão não pode ser alterada depois de criar a instância.</p>
      </div>
      {:else}
      <div class="field">
        <span class="field-label">Loader</span>
        <div class="segmented" role="group" aria-label="Loader">
          <button
            type="button"
            class:active={loaderType === "vanilla"}
            onclick={() => selectLoader("vanilla")}
          >
            Vanilla
          </button>
          <button
            type="button"
            class:active={loaderType === "fabric"}
            onclick={() => selectLoader("fabric")}
          >
            Fabric
          </button>
        </div>
      </div>

      <div class="field">
        <label for="inst-mc">Versão</label>
        <select
          id="inst-mc"
          value={mcVersion}
          onchange={handleMcChange}
          disabled={loadingMc || mcVersions.length === 0}
        >
          {#if loadingMc}
            <option value="">Carregando versões…</option>
          {:else if mcVersions.length === 0}
            <option value="">Nenhuma versão disponível</option>
          {:else}
            {#each mcVersions as ver}
              <option value={ver}>{ver}</option>
            {/each}
          {/if}
        </select>
      </div>
      {/if}

      <div class="advanced-section">
        <button
          type="button"
          class="advanced-toggle"
          onclick={() => (showAdvanced = !showAdvanced)}
          aria-expanded={showAdvanced}
        >
          <span class="chevron">{showAdvanced ? "▾" : "▸"}</span>
          <span>Avançado</span>
        </button>

        {#if showAdvanced}
          <div class="advanced-body">
            {#if loaderType === "fabric"}
              <div class="field">
                <label for="inst-loader-ver">Versão do loader (Fabric)</label>
                <select
                  id="inst-loader-ver"
                  bind:value={loaderVersion}
                  disabled={loadingLoaders || loaderVersions.length === 0}
                >
                  {#if loadingLoaders}
                    <option value="">Carregando…</option>
                  {:else if loaderVersions.length === 0}
                    <option value="">Padrão estável</option>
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
                <label for="inst-mem">Memória</label>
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
              <label for="inst-jvm">Argumentos JVM extras (um por linha)</label>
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

      {#if errorMsg}
        <p class="inline-error">{errorMsg}</p>
      {/if}

      <div class="modal-actions">
        <button type="button" class="btn" onclick={onclose} disabled={saving}>
          Cancelar
        </button>
        <button
          type="submit"
          class="btn btn-primary"
          disabled={saving || loadingMc || !mcVersion}
        >
          {saving ? "Salvando…" : mode === "edit" ? "Salvar" : "Criar"}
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
    grid-template-columns: 1fr 1fr;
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

  textarea {
    resize: vertical;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 12px;
  }
</style>
