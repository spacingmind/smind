import { createPreferenceStore } from "@/stores/create-preference-store";
import { readTaskBudgets, writeTaskBudgets } from "@/lib/sidebar-preferences";

/** The "Task budgets" feature switch (Settings > General > Features): when off the header offers no "Set budget" entry. */
export const useTaskBudgetsStore = createPreferenceStore(readTaskBudgets, writeTaskBudgets);
