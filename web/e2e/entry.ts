import { expect, type Page } from '@playwright/test';
import { existsSync, statSync } from 'node:fs';

// Sum the actual JS requests, including all dependencies of the entry
// script. A future chunk split must not make a regression invisible.
export function checkEntry(entry: Page) {
  const scripts = new Set<string>();
  entry.on('response', r => {
    const path = new URL(r.url()).pathname;
    if (path.startsWith('/assets/') && path.endsWith('.js')) scripts.add(path);
  });
  return () => {
    const chunks = [];
    expect(scripts.size).toBeGreaterThan(0);
    let bytes = 0;
    let gzip = 0;
    for (const path of scripts) {
      const file = new URL('../dist' + path, import.meta.url);
      // The server serves tiny chunks as-is when compress.mjs skipped them.
      const compressed = new URL(file.href + '.gz');
      const chunk = { file: path, bytes: statSync(file).size, gzip: statSync(existsSync(compressed) ? compressed : file).size };
      bytes += chunk.bytes;
      gzip += chunk.gzip;
      chunks.push(chunk);
      expect(path).not.toMatch(/DoctorView|analysisReport|AdminView|ToolsView/);
    }
    expect(bytes).toBeLessThanOrEqual(650 * 1024);
    expect(gzip).toBeLessThanOrEqual(180 * 1024);
    return chunks;
  };
}
