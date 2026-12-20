import { en } from "./locales/en";

export type Locale = "pt-BR" | "en-US";

// Portuguese is the source language: the key itself is the pt-BR text.
const state = $state({ locale: "pt-BR" as Locale });

export function getLocale(): Locale {
  return state.locale;
}

export function setLocale(l: Locale) {
  state.locale = l;
  document.documentElement.lang = l;
}

export function detectLocale(saved?: string): Locale {
  if (saved === "pt-BR" || saved === "en-US") return saved;
  const nav = typeof navigator !== "undefined" ? navigator.language : "";
  return nav.startsWith("pt") ? "pt-BR" : "en-US";
}

export function t(key: string, params?: Record<string, string | number>): string {
  const translated =
    state.locale === "en-US" && Object.prototype.hasOwnProperty.call(en, key) ? en[key] : key;
  if (!params) return translated;
  let out = translated;
  for (const [name, value] of Object.entries(params)) {
    out = out.split(`{${name}}`).join(String(value));
  }
  return out;
}
