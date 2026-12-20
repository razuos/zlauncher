<script lang="ts">
  import * as DialogService from "../../bindings/zlauncher/cmd/zlauncher/dialogservice.js";
  import * as AppService from "../../bindings/zlauncher/internal/app/app.js";
  import type { InstanceView } from "../../bindings/zlauncher/internal/app/models.js";
  import { t } from "./i18n.svelte";
  import { ExportOptions } from "../../bindings/zlauncher/internal/exportimport/models.js";

  interface Props {
    instance: InstanceView;
    onclose: () => void;
    onexported: (destPath: string) => void;
  }

  let { instance, onclose, onexported }: Props = $props();

  let format = $state<"zip" | "mrpack">("zip");
  let includeOptions = $state(true);
  let includeSaves = $state(false);
  let exporting = $state(false);
  let errorMsg = $state("");

  function errorText(err: unknown): string {
    if (err instanceof Error) return err.message;
    if (typeof err === "string") return err;
    return t("Não foi possível exportar a instância.");
  }

  async function handleExport() {
    errorMsg = "";
    exporting = true;
    try {
      if (format === "mrpack") {
        const dest = await DialogService.PickExportMrpack(instance.name);
        if (!dest) {
          exporting = false;
          return;
        }
        await AppService.ExportMrpack(instance.id, dest, includeOptions);
        onexported(dest);
        return;
      }
      const dest = await DialogService.PickExportZip(instance.name);
      if (!dest) {
        exporting = false;
        return;
      }
      await AppService.ExportInstance(
        instance.id,
        dest,
        new ExportOptions({
          IncludeOptions: includeOptions,
          IncludeSaves: includeSaves,
        }),
      );
      onexported(dest);
    } catch (err) {
      errorMsg = errorText(err);
    } finally {
      exporting = false;
    }
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === "Escape" && !exporting) {
      onclose();
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<div
  class="modal-backdrop"
  role="presentation"
  onclick={(e) => {
    if (e.target === e.currentTarget && !exporting) onclose();
  }}
>
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="export-modal-title">
    <h2 id="export-modal-title">{t("Exportar “{name}”", { name: instance.name })}</h2>

    <div class="segmented" role="group" aria-label={t("Formato")}>
      <button
        type="button"
        class:active={format === "zip"}
        disabled={exporting}
        onclick={() => (format = "zip")}
      >
        {t("Completo (.zip)")}
      </button>
      <button
        type="button"
        class:active={format === "mrpack"}
        disabled={exporting}
        onclick={() => (format = "mrpack")}
      >
        {t("Modpack (.mrpack)")}
      </button>
    </div>

    {#if format === "zip"}
      <p class="hint">
        {t("Mods, configurações de mods, resource packs e shader packs são sempre incluídos.")}
      </p>
    {:else}
      <p class="hint">{t("Leve. Os mods são baixados ao importar.")}</p>
    {/if}

    <label class="checkbox-row">
      <input type="checkbox" bind:checked={includeOptions} disabled={exporting} />
      <span>{t("Incluir configurações (options.txt)")}</span>
    </label>

    {#if format === "zip"}
      <label class="checkbox-row">
        <input type="checkbox" bind:checked={includeSaves} disabled={exporting} />
        <span>{t("Incluir mundos")}</span>
      </label>
    {/if}

    {#if errorMsg}
      <p class="inline-error">{errorMsg}</p>
    {/if}

    <div class="modal-actions">
      <button type="button" class="btn" onclick={onclose} disabled={exporting}>
        {t("Cancelar")}
      </button>
      <button type="button" class="btn btn-primary" onclick={handleExport} disabled={exporting}>
        {exporting ? t("Exportando…") : t("Exportar…")}
      </button>
    </div>
  </div>
</div>

<style>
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

  .hint {
    margin: 0 0 14px;
    font-size: 13px;
    color: var(--text-muted);
  }

  .checkbox-row {
    display: flex;
    align-items: center;
    gap: 9px;
    padding: 6px 0;
    cursor: pointer;
    font-size: 14px;
  }

  .checkbox-row input[type="checkbox"] {
    width: 16px;
    height: 16px;
    accent-color: var(--accent);
    cursor: pointer;
  }
</style>
