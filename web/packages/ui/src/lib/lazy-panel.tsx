import { useEffect, useState, type ComponentType, type JSX } from "react";

/**
 * A code-split panel that renders synchronously once its chunk has loaded (unlike `React.lazy`, which always
 * suspends one more time per mount): `Panel` shows `fallback` while the chunk loads, then the real component;
 * `preload()` starts the load early and is what tests await so the panel is there on the first render.
 */
export function createLazyPanel<P extends object>(
  load: () => Promise<ComponentType<P>>,
  fallback: JSX.Element | null = null,
): { Panel: (props: P) => JSX.Element | null; preload: () => Promise<void> } {
  let loaded: ComponentType<P> | null = null;
  let pending: Promise<void> | null = null;
  const preload = (): Promise<void> => {
    pending ??= load().then((component) => {
      loaded = component;
    });
    return pending;
  };
  function Panel(props: P): JSX.Element | null {
    const [, setTick] = useState(0);
    useEffect(() => {
      if (loaded) return;
      let live = true;
      void preload().then(() => live && setTick((n) => n + 1));
      return () => {
        live = false;
      };
    }, []);
    const Component = loaded;
    return Component ? <Component {...props} /> : fallback;
  }
  return { Panel, preload };
}
