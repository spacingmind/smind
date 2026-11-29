import { expect, it, vi } from "vitest";

import { fetchBuildId } from "./build-id";

const HASH = "0123456789abcdef".repeat(4);
const responds = (text: string, status = 200) => vi.fn(async () => new Response(text, { status }));

it("build_id_comes_from_the_published_bundle_hash", async () => {
  const fetchFn = responds(`${HASH}\n`);
  await expect(fetchBuildId(fetchFn)).resolves.toBe(HASH.slice(0, 12));
  // the page's own file, by relative URL
  expect(fetchFn).toHaveBeenCalledExactlyOnceWith("bundle-sha256.txt");
  // anything else a broken deploy could serve is not a build id: wrong length, uppercase, an error page's HTML
  for (const text of [HASH.slice(1), HASH.toUpperCase(), "<html>Not Found</html>"]) {
    await expect(fetchBuildId(responds(text))).resolves.toBeNull();
  }
  // a 404 and a network failure both mean no build id, and neither may throw
  await expect(fetchBuildId(responds("gone", 404))).resolves.toBeNull();
  await expect(fetchBuildId(vi.fn(async () => { throw new TypeError("network"); }))).resolves.toBeNull();
});
