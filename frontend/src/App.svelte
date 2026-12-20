<script lang="ts">
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import * as AppEvents from "../bindings/events/index.js";
  import * as DialogService from "../bindings/zlauncher/cmd/zlauncher/dialogservice.js";
  import * as AppService from "../bindings/zlauncher/internal/app/app.js";
  import {
    SystemInfo,
    type ErrorEvent,
    type GameExitedEvent,
    type GameStartedEvent,
    type InstanceView,
    type PrepareProgressEvent,
  } from "../bindings/zlauncher/internal/app/models.js";
  import CopyWorldModal from "./lib/CopyWorldModal.svelte";
  import ModsModal from "./lib/ModsModal.svelte";
  import ExportModal from "./lib/ExportModal.svelte";
  import InstanceModal from "./lib/InstanceModal.svelte";
  import { t, setLocale, detectLocale, getLocale, type Locale } from "./lib/i18n.svelte";

  interface Notice {
    kind: "error" | "warning" | "info";
    message: string;
  }

  interface CrashBanner {
    id: string;
    name: string;
  }

  const PLAYER_NAME_RE = /^[A-Za-z0-9_]{3,16}$/;

  let instances = $state<InstanceView[]>([]);
  let selectedId = $state("");
  let loading = $state(true);

  let playerName = $state("");
  let savedPlayerName = $state("");
  let playerError = $state("");

  let systemInfo = $state<SystemInfo>(
    new SystemInfo({
      totalRAMMB: 8192,
      defaultMemoryMB: 4096,
      maxMemoryMB: 6144,
    }),
  );

  let preparing = $state<Record<string, PrepareProgressEvent>>({});
  let openMenuId = $state<string | null>(null);

  let notice = $state<Notice | null>(null);
  let crashBanner = $state<CrashBanner | null>(null);

  let instanceModal = $state<{ mode: "create" | "edit"; instance: InstanceView | null } | null>(
    null,
  );
  let exportTarget = $state<InstanceView | null>(null);
  let copyWorldSource = $state<InstanceView | null>(null);
  let modsTarget = $state<InstanceView | null>(null);
  let deleteTarget = $state<InstanceView | null>(null);
  let importing = $state(false);
  let importProgress = $state<{ done: number; total: number } | null>(null);
  const importLabel = $derived(
    importProgress && importProgress.total > 0
      ? t("Importando… {done}/{total}", { done: importProgress.done, total: importProgress.total })
      : t("Importando…"),
  );

  const selectedInstance = $derived(instances.find((i) => i.id === selectedId) ?? null);
  const selectedProgress = $derived(selectedId ? (preparing[selectedId] ?? null) : null);
  const playerEmpty = $derived(playerName.trim() === "");
  const canPlay = $derived(
    selectedInstance !== null &&
      !selectedInstance.running &&
      selectedProgress === null &&
      PLAYER_NAME_RE.test(playerName),
  );

  function errorText(err: unknown): string {
    if (err instanceof Error) return err.message;
    if (typeof err === "string") return err;
    return t("Ocorreu um erro inesperado.");
  }

  function showNotice(kind: Notice["kind"], message: string) {
    notice = { kind, message };
  }

  function subtitle(inst: InstanceView): string {
    if (inst.loaderType === "fabric") {
      return `${inst.minecraftVersion} · Fabric`;
    }
    return inst.minecraftVersion;
  }

  function phaseLabel(p: PrepareProgressEvent): string {
    switch (p.phase) {
      case "metadata":
        return t("Preparando…");
      case "java":
        return p.total > 0
          ? t("Baixando Java ({done}/{total})", { done: p.done, total: p.total })
          : t("Baixando Java");
      case "libraries":
        return p.total > 0
          ? t("Baixando bibliotecas ({done}/{total})", { done: p.done, total: p.total })
          : t("Baixando bibliotecas");
      case "client":
        return t("Baixando o jogo");
      case "assets":
        return p.total > 0
          ? t("Baixando assets {done}/{total}", { done: p.done, total: p.total })
          : t("Baixando assets");
      default:
        return t("Preparando…");
    }
  }

  function progressPercent(p: PrepareProgressEvent): number {
    if (!p.total || p.total <= 0) return 0;
    return Math.min(100, Math.max(0, Math.round((p.done / p.total) * 100)));
  }

  async function refreshInstances(preferSelectId?: string) {
    const list = await AppService.ListInstances();
    instances = list;
    if (preferSelectId && list.some((i) => i.id === preferSelectId)) {
      selectedId = preferSelectId;
    } else if (!selectedId || !list.some((i) => i.id === selectedId)) {
      selectedId = list[0]?.id ?? "";
    }
  }

  async function savePlayerName(): Promise<boolean> {
    if (playerName === "") {
      playerError = "";
      return false;
    }
    if (playerName === savedPlayerName && PLAYER_NAME_RE.test(playerName)) {
      playerError = "";
      return true;
    }
    try {
      await AppService.SetPlayerName(playerName);
      savedPlayerName = playerName;
      playerError = "";
      return true;
    } catch (err) {
      playerError = errorText(err);
      return false;
    }
  }

  async function handlePlay() {
    if (!selectedInstance) return;
    if (playerName !== savedPlayerName) {
      const ok = await savePlayerName();
      if (!ok) return;
    }
    const id = selectedInstance.id;
    if (crashBanner?.id === id) {
      crashBanner = null;
    }
    preparing = {
      ...preparing,
      [id]: { id, phase: "metadata" as PrepareProgressEvent["phase"], done: 0, total: 0 },
    };
    try {
      await AppService.Play(id);
    } catch (err) {
      const next = { ...preparing };
      delete next[id];
      preparing = next;
      showNotice("error", errorText(err));
    }
  }

  async function handleCancelPrepare() {
    if (!selectedInstance) return;
    const id = selectedInstance.id;
    await AppService.CancelPrepare(id);
  }

  async function handleImport() {
    if (importing) return;
    importing = true;
    importProgress = null;
    try {
      const zipPath = await DialogService.PickImportZip();
      if (!zipPath) return;
      const imported = await AppService.ImportInstance(zipPath);
      await refreshInstances(imported.id);
      showNotice("info", t("Instância “{name}” importada.", { name: imported.name }));
    } catch (err) {
      showNotice("error", errorText(err));
    } finally {
      importing = false;
      importProgress = null;
    }
  }

  async function handleDuplicate(inst: InstanceView) {
    openMenuId = null;
    try {
      const dup = await AppService.DuplicateInstance(inst.id);
      await refreshInstances(dup.id);
    } catch (err) {
      showNotice("error", errorText(err));
    }
  }

  async function handleOpenDir(inst: InstanceView) {
    openMenuId = null;
    try {
      await AppService.OpenInstanceDir(inst.id);
    } catch (err) {
      showNotice("error", errorText(err));
    }
  }

  async function handleForceStop(inst: InstanceView) {
    openMenuId = null;
    try {
      await AppService.ForceStop(inst.id);
    } catch (err) {
      showNotice("error", errorText(err));
    }
  }

  async function confirmDelete() {
    if (!deleteTarget) return;
    const target = deleteTarget;
    deleteTarget = null;
    try {
      await AppService.DeleteInstance(target.id);
      if (crashBanner?.id === target.id) {
        crashBanner = null;
      }
      await refreshInstances();
    } catch (err) {
      showNotice("error", errorText(err));
    }
  }

  async function handleOpenLog(id: string) {
    try {
      await AppService.OpenLog(id);
    } catch (err) {
      showNotice("error", errorText(err));
    }
  }

  function handleWindowClick() {
    if (openMenuId !== null) {
      openMenuId = null;
    }
  }

  function handleWindowKeydown(e: KeyboardEvent) {
    if (e.key === "Escape") {
      openMenuId = null;
      if (deleteTarget) {
        deleteTarget = null;
      }
    }
  }

  function handleLocaleChange(e: Event) {
    const next = (e.currentTarget as HTMLSelectElement).value as Locale;
    setLocale(next);
    AppService.SetLocale(next).catch(() => {});
  }

  onMount(() => {
    const offProgress = Events.On(AppEvents.PrepareProgress, (ev: { data?: PrepareProgressEvent }) => {
      const p = ev.data;
      if (!p?.id) return;
      preparing = { ...preparing, [p.id]: p };
    });

    const offImport = Events.On(AppEvents.ImportProgress, (ev: { data?: { done: number; total: number } }) => {
      if (ev.data) importProgress = ev.data;
    });
    const offCancelled = Events.On("prepare:cancelled", (ev: { data?: { id?: string } }) => {
      const id = ev.data?.id;
      if (!id) return;
      const next = { ...preparing };
      delete next[id];
      preparing = next;
    });

    const offStarted = Events.On(AppEvents.GameStarted, (ev: { data?: GameStartedEvent }) => {
      const data = ev.data;
      if (!data?.id) return;
      const next = { ...preparing };
      delete next[data.id];
      preparing = next;
      instances = instances.map((i) => (i.id === data.id ? { ...i, running: true } : i));
      if (crashBanner?.id === data.id) {
        crashBanner = null;
      }
    });

    const offExited = Events.On(AppEvents.GameExited, (ev: { data?: GameExitedEvent }) => {
      const data = ev.data;
      if (!data?.id) return;
      const next = { ...preparing };
      delete next[data.id];
      preparing = next;
      const inst = instances.find((i) => i.id === data.id);
      instances = instances.map((i) => (i.id === data.id ? { ...i, running: false } : i));
      if (data.crashed) {
        crashBanner = { id: data.id, name: inst?.name ?? "" };
      }
    });

    const offError = Events.On(AppEvents.Error, (ev: { data?: ErrorEvent }) => {
      const data = ev.data;
      if (!data?.message) return;
      if (!data.warning && data.id) {
        const next = { ...preparing };
        delete next[data.id];
        preparing = next;
      }
      showNotice(data.warning ? "warning" : "error", data.message);
    });

    void (async () => {
      try {
        const [settings, sys] = await Promise.all([
          AppService.GetSettings(),
          AppService.SystemInfo(),
        ]);
        const locale = detectLocale(settings.locale);
        setLocale(locale);
        AppService.SetLocale(locale).catch(() => {});
        playerName = settings.playerName ?? "";
        savedPlayerName = playerName;
        systemInfo = sys;

        try {
          await AppService.EnsureFirstInstance();
        } catch (err) {
          showNotice("error", errorText(err));
        }

        await refreshInstances();
      } catch (err) {
        showNotice("error", errorText(err));
      } finally {
        loading = false;
      }
    })();

    return () => {
      offProgress();
      offImport();
      offCancelled();
      offStarted();
      offExited();
      offError();
    };
  });
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

<div class="shell">
  <header class="topbar">
    <h1 class="brand">zlauncher</h1>

    <div class="topbar-right">
      <select
        class="locale-select"
        aria-label={t("Idioma")}
        value={getLocale()}
        onchange={handleLocaleChange}
      >
        <option value="pt-BR">Português (Brasil)</option>
        <option value="en-US">English (US)</option>
      </select>
      <div class="player-box">
        <div class="player-input-row">
          <label for="player-name">{t("Jogador")}</label>
          <input
            id="player-name"
            type="text"
            bind:value={playerName}
            placeholder={t("Seu nome")}
            maxlength="16"
            autocomplete="off"
            class:highlight={playerEmpty}
            class:invalid={playerError !== ""}
            onblur={() => void savePlayerName()}
            onkeydown={(e) => {
              if (e.key === "Enter") {
                (e.currentTarget as HTMLInputElement).blur();
              }
            }}
          />
        </div>
        {#if playerError}
          <span class="player-error">{playerError}</span>
        {:else if playerEmpty}
          <span class="player-hint">{t("Digite seu nome para jogar")}</span>
        {/if}
      </div>
    </div>
  </header>

  {#if crashBanner}
    <div class="banner banner-error" role="alert">
      <span class="banner-text">{t("O jogo fechou com erro")}</span>
      <div class="banner-actions">
        <button
          type="button"
          class="btn btn-sm"
          onclick={() => void handleOpenLog(crashBanner!.id)}
        >
          {t("Ver log")}
        </button>
        <button
          type="button"
          class="icon-close"
          aria-label={t("Fechar aviso")}
          onclick={() => (crashBanner = null)}
        >
          ×
        </button>
      </div>
    </div>
  {/if}

  {#if notice}
    <div
      class="banner"
      class:banner-error={notice.kind === "error"}
      class:banner-warning={notice.kind === "warning"}
      class:banner-info={notice.kind === "info"}
      role="status"
    >
      <span class="banner-text">{notice.message}</span>
      <button
        type="button"
        class="icon-close"
        aria-label={t("Fechar mensagem")}
        onclick={() => (notice = null)}
      >
        ×
      </button>
    </div>
  {/if}

  <main class="content">
    {#if loading}
      <div class="empty-state">{t("Carregando…")}</div>
    {:else if instances.length === 0}
      <div class="empty-state">
        {t("Nenhuma instância ainda. Crie uma nova ou importe um arquivo .zip.")}
      </div>
    {:else}
      <ul class="instance-list" role="listbox" aria-label={t("Instâncias")}>
        {#each instances as inst (inst.id)}
          {@const isSelected = inst.id === selectedId}
          {@const isPreparing = Boolean(preparing[inst.id])}
          <li
            class="instance-item"
            class:selected={isSelected}
            role="option"
            aria-selected={isSelected}
          >
            <button
              type="button"
              class="instance-select"
              onclick={() => (selectedId = inst.id)}
            >
              <span class="indicator" aria-hidden="true">{isSelected ? "▸" : ""}</span>
              <span class="instance-info">
                <span class="instance-name">{inst.name}</span>
                <span class="instance-meta">{subtitle(inst)}</span>
              </span>
              {#if inst.running}
                <span class="badge badge-running">{t("Jogando")}</span>
              {:else if isPreparing}
                <span class="badge badge-prep">{t("Preparando")}</span>
              {/if}
            </button>

            <div class="menu-wrap">
              <button
                type="button"
                class="menu-btn"
                aria-label={t("Opções de {name}", { name: inst.name })}
                aria-expanded={openMenuId === inst.id}
                onclick={(e) => {
                  e.stopPropagation();
                  openMenuId = openMenuId === inst.id ? null : inst.id;
                }}
              >
                ⋯
              </button>

              {#if openMenuId === inst.id}
                <div
                  class="dropdown"
                  role="menu"
                  tabindex="-1"
                  onclick={(e) => e.stopPropagation()}
                  onkeydown={(e) => {
                    if (e.key === "Escape") openMenuId = null;
                  }}
                >
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => {
                      openMenuId = null;
                      instanceModal = { mode: "edit", instance: inst };
                    }}
                  >
                    {t("Editar")}
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => void handleDuplicate(inst)}
                  >
                    {t("Duplicar")}
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => {
                      openMenuId = null;
                      exportTarget = inst;
                    }}
                  >
                    {t("Exportar")}
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => {
                      openMenuId = null;
                      copyWorldSource = inst;
                    }}
                  >
                    {t("Copiar mundo…")}
                  </button>
                  {#if inst.loaderType === "fabric"}
                    <button
                      type="button"
                      role="menuitem"
                      onclick={() => {
                        openMenuId = null;
                        modsTarget = inst;
                      }}
                    >
                      {t("Mods…")}
                    </button>
                  {/if}
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => void handleOpenDir(inst)}
                  >
                    {t("Abrir pasta")}
                  </button>
                  {#if inst.running}
                    <div class="dropdown-sep"></div>
                    <button
                      type="button"
                      role="menuitem"
                      class="menu-warn"
                      onclick={() => void handleForceStop(inst)}
                    >
                      {t("Forçar fechar")}
                    </button>
                  {/if}
                  <div class="dropdown-sep"></div>
                  <button
                    type="button"
                    role="menuitem"
                    class="menu-danger"
                    disabled={inst.running || isPreparing}
                    onclick={() => {
                      openMenuId = null;
                      deleteTarget = inst;
                    }}
                  >
                    {t("Excluir")}
                  </button>
                </div>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}

    <div class="list-actions">
      <button
        type="button"
        class="btn"
        onclick={() => (instanceModal = { mode: "create", instance: null })}
      >
        {t("+ Nova instância")}
      </button>
      <button
        type="button"
        class="btn"
        disabled={importing}
        onclick={() => void handleImport()}
      >
        {importing ? importLabel : t("Importar")}
      </button>
    </div>
  </main>

  <footer class="footer">
    {#if selectedProgress}
      <div class="progress-panel">
        <div class="progress-meta">
          <span class="progress-label">{phaseLabel(selectedProgress)}</span>
          <button type="button" class="btn btn-sm" onclick={() => void handleCancelPrepare()}>
            {t("Cancelar")}
          </button>
        </div>
        <div class="progress-track" role="progressbar" aria-valuenow={progressPercent(selectedProgress)} aria-valuemin="0" aria-valuemax="100">
          {#if selectedProgress.total > 0}
            <div class="progress-fill" style:width={`${progressPercent(selectedProgress)}%`}></div>
          {:else}
            <div class="progress-fill indeterminate"></div>
          {/if}
        </div>
      </div>
    {:else if selectedInstance?.running}
      <button type="button" class="btn play-btn playing" disabled>
        {t("Jogando…")}
      </button>
    {:else}
      <button
        type="button"
        class="btn btn-primary play-btn"
        disabled={!canPlay}
        onclick={() => void handlePlay()}
      >
        {t("JOGAR")}
      </button>
    {/if}
  </footer>
</div>

{#if instanceModal}
  <InstanceModal
    mode={instanceModal.mode}
    instance={instanceModal.instance}
    {systemInfo}
    onclose={() => (instanceModal = null)}
    onsaved={(saved) => {
      instanceModal = null;
      void refreshInstances(saved.id);
    }}
  />
{/if}

{#if exportTarget}
  <ExportModal
    instance={exportTarget}
    onclose={() => (exportTarget = null)}
    onexported={() => {
      const exportedName = exportTarget?.name ?? "";
      exportTarget = null;
      showNotice("info", t("Instância “{name}” exportada.", { name: exportedName }));
    }}
  />
{/if}

{#if copyWorldSource}
  <CopyWorldModal
    instance={copyWorldSource}
    {instances}
    onclose={() => (copyWorldSource = null)}
    oncopied={(worldName, target) => {
      copyWorldSource = null;
      showNotice(
      "info",
      t("Mundo “{world}” copiado para “{target}”.", { world: worldName, target: target.name }),
    );
    }}
  />
{/if}

{#if modsTarget}
  <ModsModal instance={modsTarget} onclose={() => (modsTarget = null)} />
{/if}

{#if deleteTarget}
  <div
    class="modal-backdrop"
    role="presentation"
    onclick={(e) => {
      if (e.target === e.currentTarget) deleteTarget = null;
    }}
  >
    <div class="modal" role="dialog" aria-modal="true" aria-labelledby="delete-title">
      <h2 id="delete-title">{t("Excluir instância")}</h2>
      <p class="delete-msg">
        {t("Excluir {name}? Isso apaga mundos e mods desta instância.", { name: deleteTarget.name })}
      </p>
      <div class="modal-actions">
        <button type="button" class="btn" onclick={() => (deleteTarget = null)}>
          {t("Cancelar")}
        </button>
        <button type="button" class="btn btn-danger" onclick={() => void confirmDelete()}>
          {t("Excluir")}
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  .shell {
    display: flex;
    flex-direction: column;
    height: 100%;
  }

  .topbar {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    padding: 14px 18px;
    border-bottom: 1px solid var(--border);
    background: var(--surface);
  }

  .topbar-right {
    display: flex;
    align-items: flex-start;
    gap: 12px;
  }

  .locale-select {
    width: auto;
    padding: 5px 9px;
    font-size: 13px;
  }

  .brand {
    margin: 4px 0 0;
    font-size: 17px;
    font-weight: 700;
    letter-spacing: -0.02em;
  }

  .player-box {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 3px;
  }

  .player-input-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .player-input-row label {
    font-size: 13px;
    color: var(--text-muted);
  }

  .player-input-row input {
    width: 156px;
    padding: 5px 9px;
  }

  .player-input-row input.highlight {
    border-color: var(--warn);
    box-shadow: 0 0 0 2px var(--warn-bg);
  }

  .player-input-row input.invalid {
    border-color: var(--danger);
  }

  .player-error {
    font-size: 11px;
    color: var(--danger);
    text-align: right;
  }

  .player-hint {
    font-size: 11px;
    color: var(--warn);
  }

  .banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 9px 18px;
    font-size: 13px;
    border-bottom: 1px solid var(--border);
  }

  .banner-error {
    background: var(--danger-bg);
    border-bottom-color: var(--danger-border);
    color: #ffd5d5;
  }

  .banner-warning {
    background: var(--warn-bg);
    border-bottom-color: var(--warn-border);
    color: #ffe8b3;
  }

  .banner-info {
    background: var(--info-bg);
    border-bottom-color: var(--info-border);
    color: #cff5df;
  }

  .banner-text {
    flex: 1;
  }

  .banner-actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .icon-close {
    background: none;
    border: none;
    color: inherit;
    font-size: 18px;
    line-height: 1;
    padding: 2px 4px;
    opacity: 0.75;
  }

  .icon-close:hover {
    opacity: 1;
  }

  .content {
    flex: 1;
    overflow-y: auto;
    padding: 14px 18px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .empty-state {
    color: var(--text-muted);
    text-align: center;
    padding: 36px 12px;
  }

  .instance-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .instance-item {
    display: flex;
    align-items: center;
    border: 1px solid transparent;
    border-radius: var(--radius);
    background: var(--surface);
    transition: background 0.12s ease, border-color 0.12s ease;
  }

  .instance-item:hover {
    background: var(--surface-hover);
  }

  .instance-item.selected {
    background: var(--surface-active);
    border-color: var(--accent);
  }

  .instance-select {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    background: none;
    border: none;
    padding: 11px 8px 11px 12px;
    text-align: left;
  }

  .indicator {
    width: 12px;
    color: var(--accent);
    font-size: 14px;
    flex-shrink: 0;
  }

  .instance-info {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .instance-name {
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .instance-meta {
    font-size: 12px;
    color: var(--text-muted);
  }

  .badge {
    font-size: 11px;
    font-weight: 600;
    padding: 2px 7px;
    border-radius: 999px;
    flex-shrink: 0;
  }

  .badge-running {
    background: var(--info-bg);
    color: #7ee2a8;
  }

  .badge-prep {
    background: var(--warn-bg);
    color: #f5cc74;
  }

  .menu-wrap {
    position: relative;
    padding-right: 6px;
  }

  .menu-btn {
    width: 32px;
    height: 32px;
    border-radius: 6px;
    border: none;
    background: transparent;
    color: var(--text-muted);
    font-size: 18px;
    line-height: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .menu-btn:hover {
    background: rgba(255, 255, 255, 0.08);
    color: var(--text);
  }

  .dropdown {
    position: absolute;
    right: 6px;
    top: 36px;
    min-width: 158px;
    background: #20232e;
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    padding: 4px;
    box-shadow: 0 12px 28px rgba(0, 0, 0, 0.45);
    z-index: 30;
    display: flex;
    flex-direction: column;
  }

  .dropdown button {
    background: none;
    border: none;
    border-radius: 5px;
    padding: 7px 10px;
    text-align: left;
    font-size: 13px;
    color: var(--text);
  }

  .dropdown button:hover:not(:disabled) {
    background: rgba(255, 255, 255, 0.08);
  }

  .dropdown button.menu-warn {
    color: var(--warn);
  }

  .dropdown button.menu-danger {
    color: var(--danger);
  }

  .dropdown-sep {
    height: 1px;
    background: var(--border);
    margin: 4px 0;
  }

  .list-actions {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }

  .footer {
    padding: 14px 18px;
    border-top: 1px solid var(--border);
    background: var(--surface);
  }

  .play-btn {
    width: 100%;
    height: 44px;
    font-size: 15px;
    letter-spacing: 0.04em;
  }

  .play-btn.playing {
    background: var(--surface-active);
    border-color: var(--border-strong);
    color: var(--text-muted);
    letter-spacing: normal;
  }

  .progress-panel {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .progress-meta {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }

  .progress-label {
    font-size: 13px;
    color: var(--text);
    font-variant-numeric: tabular-nums;
  }

  .btn-sm {
    padding: 4px 10px;
    font-size: 12px;
  }

  .progress-track {
    width: 100%;
    height: 8px;
    border-radius: 999px;
    background: var(--bg);
    overflow: hidden;
    border: 1px solid var(--border);
  }

  .progress-fill {
    height: 100%;
    background: var(--accent);
    transition: width 0.12s linear;
  }

  .progress-fill.indeterminate {
    width: 35%;
    animation: slide 1.1s ease-in-out infinite;
  }

  @keyframes slide {
    0% {
      transform: translateX(-100%);
    }
    100% {
      transform: translateX(320%);
    }
  }

  .delete-msg {
    margin: 0;
    color: var(--text-muted);
    font-size: 14px;
  }
</style>
