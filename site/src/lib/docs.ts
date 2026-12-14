import type { MarkdownInstance } from "astro";
import { GUIDE_ORDER } from "../../build/llms-docs.mjs";
import type { Locale } from "../i18n";

export type ManualEntry = { slug: string; command: string; short: string; parent?: string; children?: string[] };
export const manualIndex: ManualEntry[] = (await import("../content/manual/index.json")).default;

const manualFiles = import.meta.glob<MarkdownInstance<{ slug: string; command: string; short: string; parent?: string }>>("../content/manual/*.md", { eager: true });
export const manualPages = Object.values(manualFiles).map((m) => m);
export function manualBySlug(slug: string) {
  return manualPages.find((m) => m.frontmatter.slug === slug);
}

type GuideModule = MarkdownInstance<{ title: string }>;
const guideFiles = import.meta.glob<GuideModule>("../content/guides/*.md", { eager: true });
export const guides = Object.entries(guideFiles).map(([file, mod]) => ({ slug: file.split("/").pop()!.replace(/\.md$/, ""), mod }));
export const guideOrder: readonly string[] = GUIDE_ORDER;
export const guidesSorted = [...guides].sort((a, b) => guideOrder.indexOf(a.slug) - guideOrder.indexOf(b.slug));

// Some guides are also written per language: src/content/guides/<locale>/<slug>.md.
const localizedFiles = import.meta.glob<GuideModule>("../content/guides/*/*.md", { eager: true });
export const localizedGuides = Object.entries(localizedFiles).map(([file, mod]) => {
  const parts = file.split("/");
  return { locale: parts[parts.length - 2] as Locale, slug: parts[parts.length - 1].replace(/\.md$/, ""), mod };
});
export function localizedGuide(locale: Locale, slug: string) {
  return localizedGuides.find((g) => g.locale === locale && g.slug === slug);
}
/** Every locale a guide exists in, English first. */
export function guideLocales(slug: string): Locale[] {
  return ["en", ...localizedGuides.filter((g) => g.slug === slug).map((g) => g.locale)];
}
