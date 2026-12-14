import { createPreferenceStore } from "@/stores/create-preference-store";
import { readModelShortlists, writeModelShortlists, type ModelShortlists } from "@/lib/model-shortlist";

/** The model picker's per-daemon, per-provider "shown first" ids (issue 1130) as one shared copy, so every open picker agrees. */
export const useModelShortlistStore = createPreferenceStore<ModelShortlists>(readModelShortlists, writeModelShortlists);
