import { defineCollection, z } from "astro:content";
import { docsLoader, i18nLoader } from "@astrojs/starlight/loaders";
import { docsSchema, i18nSchema } from "@astrojs/starlight/schema";

export const collections = {
  docs: defineCollection({
    loader: docsLoader(),
    // errorCode: shown as a large badge by src/components/Hero.astro on the error pages (404.md, 500.md, …).
    schema: docsSchema({ extend: z.object({ errorCode: z.number().int().optional() }) }),
  }),
  // Starlight looks up UI-string translations here; defining it (with src/content/i18n/en.json) silences the
  // "collection i18n does not exist or is empty" warning. Add keys to en.json to override Starlight's labels.
  i18n: defineCollection({ loader: i18nLoader(), schema: i18nSchema() }),
};
