# Política de dependências e compatibilidade

O objetivo desta política é manter builds reproduzíveis e evitar que versões
muito novas entrem no projeto sem pinagem rigorosa, revisão e cobertura de
testes. Dependências são parte da superfície de estabilidade: atualizar uma
biblioteca é uma mudança de produto, não uma tarefa de manutenção invisível.

## Regras obrigatórias

### Frontend (npm)

- `frontend/package.json` declara **versões exatas** em `dependencies` e
  `devDependencies` (sem `^`, `~`, `>`, `<`, `*`, `latest` ou URLs móveis).
- `frontend/package-lock.json` (lockfile v3) é versionado e mantido em sincronia
  com o `package.json`.
- Instalações em CI, Docker, `run.sh`, Makefile e scripts usam `npm ci`, nunca
  `npm install`, para que o lockfile seja a única fonte do grafo instalado.
- `frontend/.npmrc` mantém `save-exact=true`, `package-lock=true` e
  `engine-strict=true`.
- O Node.js de desenvolvimento/CI é fixado em `22.22.2` (`frontend/.nvmrc`,
  workflow e `engines`). Versões mais novas de Node só entram depois de rodar
  toda a suíte, incluindo E2E e regressão visual.

### Backend Go

- `backend/go.mod` e `backend/go.sum` são versionados; versões de módulos são
  exatas e não usam `@latest` nem toolchains móveis.
- A inicialização local baixa exatamente o que está em `go.mod`/`go.sum`
  (`go mod download`). `go mod tidy` é reservado para mudanças intencionais de
  dependência e revisado em conjunto com o diff do `go.mod`/`go.sum`.
- O CI usa a versão declarada em `backend/go.mod` (`go-version-file`).

### Worker Rust

- `embedding-worker/Cargo.lock` é versionado e todos os builds/testes de
  automação usam `--locked`.
- `embedding-worker/Cargo.toml` mantém `rust-version = "1.88"` e o CI fixa o
  toolchain em `1.88.0`. Dependências diretas críticas, como `model2vec-rs`,
  usam pin exato (`=`).

### Imagens Docker

- Imagens-base usam tag de versão explícita; `:latest` é proibido no
  `Dockerfile`.
- Antes de publicar uma imagem para acesso remoto, prefira fixar também o
  digest (`@sha256:...`) das imagens-base e revisar as atualizações junto com o
  changelog da distribuição.

## Como adotar uma versão nova

1. **Espere a janela de maturação:** pelo menos 7 dias após o release para
   patches/minors e 14 dias para majors ou bibliotecas estruturais (Solid,
   Vite, TipTap, CodeMirror, drivers SQLite, Playwright, Vitest).
2. **Leia o changelog e as notas de migração** procurando mudanças de
   comportamento, requisitos de Node/Go/Rust e depreciações.
3. **Atualize de forma deliberada:** edite a versão exata no `package.json` e
   regenere o lockfile; no Go use `go get módulo@vX.Y.Z` seguido de
   `go mod tidy`; no Rust o `Cargo.lock` deve ser atualizado com `cargo update`
   de forma isolada.
4. **Não misture atualização de dependência com mudança funcional** no mesmo
   commit/PR, salvo quando a mudança for necessária para corrigir uma
   incompatibilidade.
5. **Rode a validação completa:** `node scripts/check-dependency-policy.mjs`,
   `make test`, `make test-e2e` (incluindo testes visuais) e o build Docker.
   Mudanças de snapshot visual devem ser revisadas e commitadas à parte.
6. **Segurança:** vulnerabilidades críticas podem acelerar a janela de
   maturação, mas ainda exigem pin exato, lockfile atualizado e suíte completa.

## Automação e revisão

- O job `dependencies` do CI executa `node scripts/check-dependency-policy.mjs`
  e falha se houver range no `package.json`, lockfile divergente, `npm install`
  em automação, `cargo` sem `--locked` ou imagem `:latest` no `Dockerfile`.
- Renovate/Dependabot, se configurados, devem abrir PRs agrupados, respeitar a
  janela mínima de maturação e nunca fazer merge automático de majors.
- Atualizações de lockfile são revisadas como qualquer outro código: o diff
  deve mostrar apenas as versões esperadas e, quando publicados pelo registro,
  seus hashes de integridade.
