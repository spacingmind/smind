import { create } from "zustand";

/** One hop made from a Related panel row: the task it left and the task it opened. */
export interface RelatedHop {
  fromTaskId: number;
  fromTitle: string;
  toTaskId: number;
}

interface RelatedBackState {
  hops: RelatedHop[];
  push: (hop: RelatedHop) => void;
  /** Removes and returns the newest hop. */
  pop: () => RelatedHop | undefined;
}

/**
 * The trail of tasks opened from a Related panel row (UX flow 2), so the opened task can offer Back. In memory only:
 * a reload starts with no trail. Only the newest hop is offered, and only on the task it opened.
 */
export const useRelatedBackStore = create<RelatedBackState>()((set, get) => ({
  hops: [],
  push: (hop) => set((s) => ({ hops: [...s.hops.slice(-19), hop] })),
  pop: () => {
    const last = get().hops.at(-1);
    if (last) set((s) => ({ hops: s.hops.slice(0, -1) }));
    return last;
  },
}));
