import { attestProvenance } from '@actions/attest';
import { createHash } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { readdir, writeFile } from 'node:fs/promises';
import { basename, join } from 'node:path';

const [directory, outputName] = process.argv.slice(2);
if (!directory || !outputName || basename(outputName) !== outputName || !outputName.endsWith('.sigstore.json')) {
  throw new Error('Provide an artifact directory and a provenance bundle filename');
}
if (!process.env.GH_TOKEN || !process.env.ACTIONS_ID_TOKEN_REQUEST_URL) {
  throw new Error('Provenance signing requires a GitHub Actions token and OIDC permission');
}
const entries = await readdir(directory, { withFileTypes: true });
if (!entries.length || entries.some((entry) => !entry.isFile() || entry.name.endsWith('.sigstore.json'))) {
  throw new Error('Expected fresh regular artifacts without an existing provenance bundle');
}
const subjects = [];
for (const entry of entries.sort((left, right) => left.name.localeCompare(right.name))) {
  const hash = createHash('sha256');
  for await (const data of createReadStream(join(directory, entry.name))) hash.update(data);
  subjects.push({ name: entry.name, digest: { sha256: hash.digest('hex') } });
}

// Personal private repositories cannot persist attestations in GitHub's API.
// The same private Sigstore signature is exported and verified as a bundle.
const result = await attestProvenance({
  subjects,
  token: process.env.GH_TOKEN,
  sigstore: 'github',
  skipWrite: true,
});
await writeFile(join(directory, outputName), `${JSON.stringify(result.bundle)}\n`, { flag: 'wx' });
console.log(`Signed build provenance for ${subjects.length} artifacts`);
