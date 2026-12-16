<script lang="ts">
  import * as DialogService from "../../bindings/zlauncher/cmd/zlauncher/dialogservice.js";
  import * as AppService from "../../bindings/zlauncher/internal/app/app.js";
  import type { InstanceView } from "../../bindings/zlauncher/internal/app/models.js";
  import { ExportOptions } from "../../bindings/zlauncher/internal/exportimport/models.js";

  interface Props {
    instance: InstanceView;
    onclose: () => void;
    onexported: (destPath: string) => void;
  }

  let { instance, onclose, onexported }: Props = $props();

  let includeOptions = $state(true);
  let includeSaves = $state(false);
  let exporting = $state(false);
  let errorMsg = $state("");

  function errorText(err: unknown): string {
    if (err instanceof Error) return err.message;
    if (typeof err === "string") return err;
    return "Não foi possível exportar a instância.";
  }

  async function handleExport() {
    errorMsg = "";
    exporting = true;
    try {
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
    <h2 id="export-modal-title">Exportar “{instance.name}”</h2>

    <p class="hint">
      Mods, configurações de mods, resource packs e shader packs são sempre incluídos.
    </p>

    <label class="checkbox-row">
      <input type="checkbox" bind:checked={includeOptions} disabled={exporting} />
      <span>Incluir configurações (options.txt)</span>
    </label>

    <label class="checkbox-row">
      <input type="checkbox" bind:checked={includeSaves} disabled={exporting} />
      <span>Incluir mundos</span>
    </label>

    {#if errorMsg}
      <p class="inline-error">{errorMsg}</p>
    {/if}

    <div class="modal-actions">
      <button type="button" class="btn" onclick={onclose} disabled={exporting}>
        Cancelar
      </button>
      <button type="button" class="btn btn-primary" onclick={handleExport} disabled={exporting}>
        {exporting ? "Exportando…" : "Exportar…"}
      </button>
    </div>
  </div>
</div>

<style>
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
