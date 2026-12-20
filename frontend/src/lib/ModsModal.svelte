<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../bindings/zlauncher/internal/app/app.js";
  import type { InstanceView } from "../../bindings/zlauncher/internal/app/models.js";
  import type { Mod } from "../../bindings/zlauncher/internal/mods/models.js";
  import type { SearchHit } from "../../bindings/zlauncher/internal/modrinth/models.js";
  import { getLocale, t } from "./i18n.svelte";

  interface Props {
    instance: InstanceView;
    onclose: () => void;
  }

  let { instance, onclose }: Props = $props();

  let tab = $state<"installed" | "search">("installed");
  let mods = $state<Mod[]>([]);
  let loadingMods = $state(true);
  let confirmRemove = $state("");
  let busy = $state(false);
  let installing = $state("");
  let query = $state("");
  let hits = $state<SearchHit[]>([]);
  let searching = $state(false);
  let searchSeq = 0;
  let errorMsg = $state("");

  function errorText(err: unknown): string {
    if (err instanceof Error) return err.message;
    if (typeof err === "string") return err;
    return t("Ocorreu um erro inesperado.");
  }

  function installedOf(hit: SearchHit): Mod | undefined {
    return mods.find((m) => m.projectId === hit.project_id);
  }

  // Runs a mod operation, then reloads the list so the UI reflects the disk even on failure.
  async function act(fn: () => Promise<void>) {
    errorMsg = "";
    busy = true;
    try {
      await fn();
    } catch (err) {
      errorMsg = errorText(err);
    }
    try {
      mods = await AppService.ListMods(instance.id);
    } catch (err) {
      errorMsg = errorText(err);
    } finally {
      busy = false;
    }
  }

  async function install(hit: SearchHit) {
    installing = hit.project_id;
    try {
      await act(() => AppService.InstallMod(instance.id, hit.project_id));
    } finally {
      installing = "";
    }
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
      const res = await AppService.SearchMods(instance.id, q);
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
    const q = query.trim();
    const timer = setTimeout(() => void runSearch(q), 300);
    return () => clearTimeout(timer);
  });

  onMount(async () => {
    try {
      mods = await AppService.ListMods(instance.id);
    } catch (err) {
      errorMsg = errorText(err);
    } finally {
      loadingMods = false;
    }
  });

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === "Escape" && !busy) onclose();
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<div
  class="modal-backdrop"
  role="presentation"
  onclick={(e) => {
    if (e.target === e.currentTarget && !busy) onclose();
  }}
>
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="mods-title">
    <h2 id="mods-title">{t("Mods de “{name}”", { name: instance.name })}</h2>

    <div class="segmented" role="tablist">
      <button
        type="button"
        role="tab"
        aria-selected={tab === "installed"}
        class:active={tab === "installed"}
        onclick={() => (tab = "installed")}
      >
        {t("Instalados")}
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={tab === "search"}
        class:active={tab === "search"}
        onclick={() => (tab = "search")}
      >
        {t("Buscar")}
      </button>
    </div>

    {#if tab === "installed"}
      {#if loadingMods}
        <p class="hint">{t("Carregando mods…")}</p>
      {:else if mods.length === 0}
        <p class="hint">{t("Nenhum mod instalado.")}</p>
      {:else}
        <ul class="list">
          {#each mods as mod (mod.file)}
            <li class="row">
              {#if mod.iconUrl}
                <img class="icon" src={mod.iconUrl} alt="" />
              {:else}
                <span class="icon icon-empty" aria-hidden="true"></span>
              {/if}
              <div class="info">
                <span class="title">{mod.title || mod.file}</span>
                {#if mod.versionNumber}
                  <span class="sub">{mod.versionNumber}</span>
                {/if}
              </div>
              {#if confirmRemove === mod.file}
                <span class="confirm">
                  {t("Remover {name}?", { name: mod.title || mod.file })}
                  <button
                    type="button"
                    class="btn btn-danger btn-small"
                    disabled={busy}
                    onclick={() => {
                      confirmRemove = "";
                      void act(() => AppService.RemoveMod(instance.id, mod.file));
                    }}
                  >
                    {t("Sim")}
                  </button>
                  <button
                    type="button"
                    class="btn btn-small"
                    disabled={busy}
                    onclick={() => (confirmRemove = "")}
                  >
                    {t("Não")}
                  </button>
                </span>
              {:else}
                <label class="toggle">
                  <input
                    type="checkbox"
                    checked={mod.enabled}
                    disabled={busy}
                    aria-label={t("Ativar {name}", { name: mod.title || mod.file })}
                    onchange={(e) => {
                      const enabled = e.currentTarget.checked;
                      void act(() => AppService.SetModEnabled(instance.id, mod.file, enabled));
                    }}
                  />
                </label>
                <button
                  type="button"
                  class="btn btn-small"
                  disabled={busy}
                  onclick={() => (confirmRemove = mod.file)}
                >
                  {t("Remover")}
                </button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    {:else}
      <div class="field">
        <label for="mods-query">{t("Buscar no Modrinth")}</label>
        <input
          id="mods-query"
          type="search"
          placeholder={t("Nome do mod")}
          bind:value={query}
          disabled={busy}
        />
      </div>

      {#if searching}
        <p class="hint">{t("Buscando…")}</p>
      {:else if query.trim() && hits.length === 0}
        <p class="hint">{t("Nenhum resultado.")}</p>
      {:else}
        <ul class="list">
          {#each hits as hit (hit.project_id)}
            {@const local = installedOf(hit)}
            <li class="row">
              {#if hit.icon_url}
                <img class="icon" src={hit.icon_url} alt="" />
              {:else}
                <span class="icon icon-empty" aria-hidden="true"></span>
              {/if}
              <div class="info">
                <span class="title">{hit.title}</span>
                <span class="desc">{hit.description}</span>
                <span class="sub">{t("{count} downloads", { count: hit.downloads.toLocaleString(getLocale()) })}</span>
              </div>
              {#if installing === hit.project_id}
                <button type="button" class="btn btn-small" disabled>{t("Instalando…")}</button>
              {:else if local}
                <button type="button" class="btn btn-small" disabled>
                  {local.enabled ? t("Instalado") : t("Instalado (desligado)")}
                </button>
              {:else}
                <button
                  type="button"
                  class="btn btn-small btn-primary"
                  disabled={busy}
                  onclick={() => void install(hit)}
                >
                  {t("Instalar")}
                </button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    {/if}

    {#if errorMsg}
      <p class="inline-error">{errorMsg}</p>
    {/if}

    <div class="modal-actions">
      <button type="button" class="btn" onclick={onclose} disabled={busy}>{t("Fechar")}</button>
    </div>
  </div>
</div>

<style>
  .hint {
    margin: 12px 0 0;
    font-size: 13px;
    color: var(--text-muted);
  }

  .segmented {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px;
    margin-bottom: 12px;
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

  .list {
    margin: 0;
    padding: 0;
    list-style: none;
    max-height: 360px;
    overflow-y: auto;
  }

  .row {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 0;
    border-bottom: 1px solid var(--border);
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

  .toggle {
    display: flex;
    align-items: center;
  }

  .confirm {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .btn-small {
    padding: 4px 10px;
    font-size: 12px;
    white-space: nowrap;
  }
</style>
