#!/usr/bin/env node

const { spawnSync } = require('child_process');
const fs = require('fs');
const path = require('path');

const root = path.resolve(__dirname, '..');
// This directory contains generated output only. Remove obsolete command pages
// before building the package's explicit man declaration.
fs.rmSync(path.join(root, 'man'), { recursive: true, force: true });
const result = spawnSync('task', ['man:generate'], {
  cwd: root,
  stdio: 'inherit',
  shell: false
});
if (result.error) {
  console.error(result.error.message);
}
if (result.status !== 0) {
  process.exit(result.status === null ? 1 : result.status);
}

// directories.man alone does not register pages when installing a tarball.
// Include every generated page in the published manifest instead.
const manifestPath = path.join(root, 'package.json');
const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8'));
manifest.man = ['man1', 'man7'].flatMap(section =>
  fs.readdirSync(path.join(root, 'man', section)).sort().map(name => `man/${section}/${name}`)
);
fs.writeFileSync(manifestPath, JSON.stringify(manifest, null, 2) + '\n');
