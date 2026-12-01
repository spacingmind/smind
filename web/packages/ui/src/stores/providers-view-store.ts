import { create } from "zustand";
import type { AccountFilter } from "@/lib/providers-view";

export type ProvidersAddDialog = "account" | "instance" | "recipe";

interface ProvidersViewState {
  selectedProviderId: string | null;
  /** The drill-down page: the list, or one provider's detail (at every width, issue 1080 decision 1). */
  view: "list" | "detail";
  /** The list page's search query (the accounts search inside a detail is `query`). */
  providerQuery: string;
  /** Which panel the single "Add provider" menu opened, if any. */
  addDialog: ProvidersAddDialog | null;
  query: string;
  filter: AccountFilter;
  sort: "name" | "status";
  connectProviderId: string | null;
  reloginAccountId: number | null;
  select(id: string): void;
  back(): void;
  setProviderQuery(q: string): void;
  setQuery(q: string): void;
  setFilter(f: AccountFilter): void;
  setSort(s: "name" | "status"): void;
  openAddDialog(kind: ProvidersAddDialog): void;
  closeAddDialog(): void;
  requestConnect(id: string): void;
  clearConnect(): void;
  requestRelogin(accountId: number, providerNavId: string): void;
  clearRelogin(): void;
  reset(): void;
}

const initial = {
  selectedProviderId: null as string | null,
  view: "list" as "list" | "detail",
  providerQuery: "",
  addDialog: null as ProvidersAddDialog | null,
  query: "",
  filter: "all" as AccountFilter,
  sort: "status" as "name" | "status",
  connectProviderId: null as string | null,
  reloginAccountId: null as number | null,
};

export const useProvidersViewStore = create<ProvidersViewState>()((set) => ({
  ...initial,
  select: (id) =>
    set({ selectedProviderId: id, view: "detail", query: "", filter: "all", sort: "status", connectProviderId: null, reloginAccountId: null }),
  back: () => set({ view: "list", connectProviderId: null, reloginAccountId: null }),
  setProviderQuery: (providerQuery) => set({ providerQuery }),
  setQuery: (query) => set({ query }),
  setFilter: (filter) => set({ filter }),
  setSort: (sort) => set({ sort }),
  openAddDialog: (addDialog) => set({ addDialog }),
  closeAddDialog: () => set({ addDialog: null }),
  requestConnect: (id) =>
    set({ selectedProviderId: id, view: "detail", query: "", filter: "all", sort: "status", connectProviderId: id, reloginAccountId: null }),
  clearConnect: () => set({ connectProviderId: null }),
  requestRelogin: (accountId, providerNavId) =>
    set({ selectedProviderId: providerNavId, view: "detail", query: "", filter: "all", sort: "status", connectProviderId: null, reloginAccountId: accountId }),
  clearRelogin: () => set({ reloginAccountId: null }),
  reset: () => set({ ...initial }),
}));

export function selectProvider(id: string): void {
  useProvidersViewStore.getState().select(id);
}
