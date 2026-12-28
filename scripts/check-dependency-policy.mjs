#!/usr/bin/env node
// Verifica a política de dependências descrita em docs/DEPENDENCY-POLICY.md.
// Este script roda sem rede e sem instalar pacotes para poder ser usado no CI
// antes de qualquer etapa de build/teste.

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const errors = [];
const exactSemver = /^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$/;
const goVersion = /^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.+-]+)?(?:\+incompatible)?$/;

function fail(message) {
  errors.push(message);
}

function read(relativePath) {
  const filePath = path.join(root, relativePath);
  if (!fs.existsSync(filePath)) {
    fail(`arquivo obrigatório ausente: ${relativePath}`);
    return "";
  }
  return fs.readFileSync(filePath, "utf8");
}

function readJSON(relativePath) {
  const contents = read(relativePath);
  if (!contents) return {};
  try {
    return JSON.parse(contents);
  } catch (error) {
    fail(`JSON inválido em ${relativePath}: ${error.message}`);
    return {};
  }
}

function checkFrontend() {
  const packagePath = "frontend/package.json";
  const lockPath = "frontend/package-lock.json";
  const pkg = readJSON(packagePath);
  const lock = readJSON(lockPath);
  const sections = ["dependencies", "devDependencies"];

  if (pkg.engines?.node !== ">=22.22.2") {
    fail(`${packagePath}: engines.node deve permanecer ">=22.22.2" conforme o toolchain testado`);
  }
  if (read("frontend/.nvmrc").trim() !== "22.22.2") {
    fail("frontend/.nvmrc deve fixar a versão 22.22.2 do Node.js");
  }

  const npmrc = read("frontend/.npmrc");
  for (const required of ["save-exact=true", "package-lock=true", "engine-strict=true"]) {
    if (!npmrc.split(/\r?\n/).map(line => line.trim()).includes(required)) {
      fail(`frontend/.npmrc deve conter ${required}`);
    }
  }

  if (lock.lockfileVersion !== 3) {
    fail(`${lockPath}: lockfileVersion deve ser 3`);
  }
  const lockRoot = lock.packages?.[""] ?? {};
  if (!lock.packages || typeof lock.packages !== "object") {
    fail(`${lockPath}: pacotes resolvidos ausentes`);
  }

  for (const section of sections) {
    const declared = pkg[section] ?? {};
    const lockedSpecs = lockRoot[section] ?? {};
    for (const [name, version] of Object.entries(declared)) {
      if (!exactSemver.test(String(version))) {
        fail(`${packagePath}: ${section}.${name} deve usar versão exata (encontrado "${version}")`);
      }
      if (lockedSpecs[name] !== version) {
        fail(`${lockPath}: ${section}.${name} está divergente do package.json (${lockedSpecs[name] ?? "ausente"} != ${version})`);
      }
      const resolved = lock.packages?.[`node_modules/${name}`];
      if (!resolved) {
        fail(`${lockPath}: entrada node_modules/${name} ausente`);
        continue;
      }
      if (resolved.version !== version) {
        fail(`${lockPath}: node_modules/${name} resolveu ${resolved.version}, esperado ${version}`);
      }
      if (resolved.integrity && !/^sha(256|512)-/.test(resolved.integrity)) {
        fail(`${lockPath}: node_modules/${name} tem integrity inválido`);
      }
      if (!resolved.resolved || !resolved.resolved.startsWith("https://")) {
        fail(`${lockPath}: node_modules/${name} sem URL resolved HTTPS`);
      }
    }
    for (const name of Object.keys(lockedSpecs)) {
      if (!(name in declared)) {
        fail(`${lockPath}: ${section}.${name} está no lockfile mas não no package.json`);
      }
    }
  }
}

function checkGo() {
  const goMod = read("backend/go.mod");
  const goSum = read("backend/go.sum");
  if (!goSum.trim()) fail("backend/go.sum está vazio");
  if (!/^module\s+\S+/m.test(goMod)) fail("backend/go.mod sem declaração module");
  if (/^\s*toolchain\s+latest\s*$/m.test(goMod)) fail("backend/go.mod não pode usar toolchain latest");

  const requireLines = [];
  let inRequireBlock = false;
  for (const rawLine of goMod.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (line.startsWith("require (")) {
      inRequireBlock = true;
      continue;
    }
    if (inRequireBlock && line === ")") {
      inRequireBlock = false;
      continue;
    }
    if (inRequireBlock && line && !line.startsWith("//")) {
      requireLines.push(line.split(/\s+/).slice(0, 2));
    } else if (line.startsWith("require ") && !line.startsWith("require (")) {
      requireLines.push(line.slice("require ".length).trim().split(/\s+/).slice(0, 2));
    }
  }
  if (requireLines.length === 0) fail("backend/go.mod sem dependências require");
  for (const [module, version] of requireLines) {
    if (!module || !version || !goVersion.test(version)) {
      fail(`backend/go.mod: versão não fixada em ${module ?? "?"} ${version ?? "?"}`);
    }
  }
}

function checkRust() {
  read("embedding-worker/Cargo.toml");
  const lock = read("embedding-worker/Cargo.lock");
  if (!lock.includes("[[package]]") || !lock.includes("checksum = ")) {
    fail("embedding-worker/Cargo.lock deve conter pacotes resolvidos com checksums");
  }
}

function checkDockerfile() {
  const dockerfile = read("Dockerfile");
  const fromLines = [...dockerfile.matchAll(/^FROM\s+(?:--platform=\S+\s+)?(\S+)/gm)].map(match => match[1]);
  if (fromLines.length === 0) fail("Dockerfile sem instruções FROM");
  for (const image of fromLines) {
    if (image.endsWith(":latest") || (!image.includes(":") && !image.includes("@sha256:"))) {
      fail(`Dockerfile: imagem-base sem tag fixa (${image})`);
    }
  }
}

function checkBuildFiles() {
  for (const file of ["Dockerfile", "Makefile", "run.sh", ".github/workflows/ci.yml"]) {
    const contents = read(file);
    if (/\bnpm\s+(install|i)\b/.test(contents)) {
      fail(`${file}: use "npm ci" em automação; "npm install" pode alterar o lockfile`);
    }
  }
  const ci = read(".github/workflows/ci.yml");
  if (!ci.includes("npm ci")) fail(".github/workflows/ci.yml deve instalar o frontend com npm ci");
  if (/cargo\s+(check|test|build)(?![^\n]*--locked)/.test(ci)) {
    fail(".github/workflows/ci.yml deve usar --locked nos comandos cargo");
  }
}

checkFrontend();
checkGo();
checkRust();
checkDockerfile();
checkBuildFiles();

if (errors.length > 0) {
  for (const error of errors) console.error(`erro: ${error}`);
  console.error(`\nPolítica de dependências violada (${errors.length} erro(s)).`);
  process.exit(1);
}
console.log("Política de dependências OK.");
