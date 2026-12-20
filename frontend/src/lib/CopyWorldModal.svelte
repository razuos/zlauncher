<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../bindings/zlauncher/internal/app/app.js";
  import type { InstanceView } from "../../bindings/zlauncher/internal/app/models.js";
  import { t } from "./i18n.svelte";

  interface Props {
    instance: InstanceView;
    instances: InstanceView[];
    onclose: () => void;
    oncopied: (worldName: string, target: InstanceView) => void;
  }

  let { instance, instances, onclose, oncopied }: Props = $props();

  let worlds = $state<string[]>([]);
  let world = $state("");
  let targetId = $state("");
  let loading = $state(true);
  let copying = $state(false);
  let errorMsg = $state("");

  const target = $derived(instances.find((i) => i.id === targetId) ?? null);

  function label(inst: InstanceView): string {
    const loader = inst.loaderType === "fabric" ? "Fabric" : "Vanilla";
    const self = inst.id === instance.id ? ` (${t("esta instância")})` : "";
    return `${inst.name} — ${loader} ${inst.minecraftVersion}${self}`;
  }

  function errorText(err: unknown): string {
    if (err instanceof Error) return err.message;
    if (typeof err === "string") return err;
    return t("Não foi possível copiar o mundo.");
  }

  onMount(async () => {
    targetId = (instances.find((i) => i.id !== instance.id) ?? instance).id;
    try {
      worlds = await AppService.ListWorlds(instance.id);
      world = worlds[0] ?? "";
    } catch (err) {
      errorMsg = errorText(err);
    } finally {
      loading = false;
    }
  });

  async function handleCopy() {
    if (!world || !target) return;
    errorMsg = "";
    copying = true;
    try {
      const name = await AppService.CopyWorld(instance.id, world, target.id);
      oncopied(name, target);
    } catch (err) {
      errorMsg = errorText(err);
    } finally {
      copying = false;
    }
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === "Escape" && !copying) onclose();
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<div
  class="modal-backdrop"
  role="presentation"
  onclick={(e) => {
    if (e.target === e.currentTarget && !copying) onclose();
  }}
>
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="copy-world-title">
    <h2 id="copy-world-title">{t("Copiar mundo de “{name}”", { name: instance.name })}</h2>

    {#if loading}
      <p class="hint">{t("Carregando mundos…")}</p>
    {:else if worlds.length === 0}
      <p class="hint">{t("Esta instância ainda não tem mundos.")}</p>
    {:else}
      <div class="field">
        <label for="cw-world">{t("Mundo")}</label>
        <select id="cw-world" bind:value={world} disabled={copying}>
          {#each worlds as w}
            <option value={w}>{w}</option>
          {/each}
        </select>
      </div>

      <div class="field">
        <label for="cw-target">{t("Copiar para")}</label>
        <select id="cw-target" bind:value={targetId} disabled={copying}>
          {#each instances as inst}
            <option value={inst.id}>{label(inst)}</option>
          {/each}
        </select>
      </div>

      <ul class="warnings">
        <li>{t("O mundo original não é alterado; é feita uma cópia.")}</li>
        <li>{t("Não copie para uma versão ")}<strong>{t("mais antiga")}</strong>{t(" do Minecraft: o mundo pode corromper.")}</li>
        <li>{t("Se o destino não tiver os mesmos mods, blocos e itens desses mods somem da cópia.")}</li>
      </ul>
    {/if}

    {#if errorMsg}
      <p class="inline-error">{errorMsg}</p>
    {/if}

    <div class="modal-actions">
      <button type="button" class="btn" onclick={onclose} disabled={copying}>
        {t("Cancelar")}
      </button>
      <button
        type="button"
        class="btn btn-primary"
        onclick={handleCopy}
        disabled={copying || !world || !target}
      >
        {copying ? t("Copiando…") : t("Copiar")}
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

  .warnings {
    margin: 4px 0 0;
    padding-left: 18px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .warnings li {
    margin: 3px 0;
  }
</style>
