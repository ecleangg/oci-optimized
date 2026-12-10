// Lists the files the app needs at runtime (one path per line, relative to the base), so the final
// image copies those instead of the 3.8 GB workspace. Upstream keeps every app's dependencies in one
// root package.json, so `pnpm deploy --prod` cannot prune. Usage: node trace.mjs <base> <entry...>
import { readdirSync } from 'node:fs';
import { nodeFileTrace } from '@vercel/nft';

const [base, ...entries] = process.argv.slice(2);
// Build tools, other apps' frameworks, other platforms' binaries and docs: never loaded at runtime.
const keep = new Set((process.env.KEEP ?? '').split(','));
const dropped = [
  '@esbuild', '@nestjs/cli', '@swc', '@tailwindcss', 'esbuild', 'eslint', 'fork-ts-checker-webpack-plugin',
  'next', 'playwright', 'playwright-core', 'prettier', 'prisma', 'rollup', 'sass', 'tailwindcss', 'tsup',
  'typescript', 'vite', '@img/sharp-libvips-linuxmusl-x64', '@img/sharp-linuxmusl-x64', '@sentry/nextjs',
  '@sentry/profiling-node', '@sentry-internal/node-cpu-profiler', 'fb-dotslash', 'react-native', 'metro',
  '@angular-devkit', '@blueprintjs', 'katex', 'caniuse-lite', 'vitest', 'metro-source-map',
].filter((p) => !keep.has(p)).map((p) => `node_modules/${p}/**`);
const { fileList } = await nodeFileTrace(entries, {
  base,
  processCwd: base,
  ignore: [
    ...dropped,
    '**/@temporalio/core-bridge/releases/{aarch64-unknown-linux-gnu,aarch64-apple-darwin,x86_64-apple-darwin,x86_64-pc-windows-msvc}/**',
    '**/*.{map,md,ts,mts,cts}',
  ],
});
// Whole package directories, not just the traced files: a package reads data files (googleapis docs,
// wasm) by path, which the tracer cannot always see.
// Prisma's runtime ships every database's wasm and engine variants; Postgres on the client engine uses one
// (no Rust query engine). The CLI (migration job only) keeps its schema wasm and its engines directory,
// which it checks for write access when an engine file is missing.
const junk = /\.(map|md|ts|mts|cts|tsbuildinfo|rs|mdx)$|\/prisma\/build\/(query_engine|query_compiler)_bg\.|@prisma\/client\/runtime\/(.*\.(mjs|wasm-base64\.js)$|(library|binary|edge|index-browser|query_engine)|query_compiler_bg\.(?!postgresql\.js$))|\/(tests?|__tests__)\/|\/core-bridge\/releases\/(?!x86_64-unknown-linux-gnu)/;
const out = new Set();
const roots = new Set();
for (const f of fileList) {
  const m = /^(.*node_modules\/(?:@[^/]+\/)?[^/]+)\//.exec(f);
  if (m) roots.add(m[1]);
  else out.add(f);
}
for (const root of roots) {
  for (const e of readdirSync(`${base}/${root}`, { recursive: true, withFileTypes: true })) {
    const p = `${e.parentPath.slice(base.length + 1)}/${e.name}`;
    if (!e.isDirectory() && !junk.test(p)) out.add(p);
  }
}
console.log([...out].join('\n'));
