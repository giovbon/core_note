# Notes Core

Uma reconstrução independente, browser-only, inspirada no modelo funcional do TriliumNext. O foco inicial é o núcleo de notas: notas, relações hierárquicas (incluindo múltiplos pais), atributos, pesquisa textual e uma interface web simples.

> Estado: núcleo inicial em desenvolvimento. Ainda não é um substituto completo do Trilium.

## Stack

- **Backend:** Go 1.26+, `net/http` (roteamento padrão), `database/sql`.
- **Banco:** SQLite via `modernc.org/sqlite` (sem CGO), WAL e FTS5.
- **Frontend:** SolidJS 2 + TypeScript + Vite.
- **Editores:** TipTap 3 para notas de texto e CodeMirror 6 para notas de código, ambos integrados diretamente ao SolidJS.
- **Semântica local:** worker Rust com `model2vec-rs` e o modelo `altomar-br/pititinga-1` por padrão; gera embeddings para notas relacionadas, sugestões de tags, destinos de captura e pesquisa semântica, armazenados no próprio SQLite.
- **Sem:** Electron, Capacitor, mobile, IA generativa, APIs externas de IA ou servidor de busca separado.

## Requisitos

- Go 1.26 ou superior.
- Node.js 22.22.2 ou superior e npm.
- Rust 1.88+ e Cargo são opcionais no desenvolvimento local; necessários para compilar o worker semântico. A imagem Docker já inclui o worker.


Na raiz do projeto, execute:

```bash
chmod +x run.sh   # somente na primeira execução, se necessário
./run.sh
```

O script automatiza a preparação e a inicialização: verifica Go e Node.js, cria uma senha aleatória em `.run/auth.env` (permissão `600`, ignorado pelo Git), valida as dependências Go com `go mod download`/`go mod verify`, instala as dependências npm com `npm ci` quando necessário e compila o worker Rust com o lockfile quando Cargo 1.88+ está disponível. Depois compila o backend com autenticação, inicia o servidor Go e o Vite, aguarda os health checks e tenta abrir o navegador. Sem Rust/Cargo, o aplicativo inicia normalmente, mas as recomendações semânticas ficam desativadas. A senha fica disponível em `.run/auth.env`; consulte com `cat .run/auth.env`. Pressione `Ctrl+C` para encerrar os dois processos.

Endereços padrão:

- Frontend: `http://localhost:5173`
- API: `http://127.0.0.1:8080`
- Banco: `data/notes.db`

Variáveis opcionais:

```bash
NO_BROWSER=1 ./run.sh                         # não abre o navegador
NOTES_DB="$HOME/notes.db" ./run.sh           # define outro arquivo SQLite
# No binário integrado, -blobs define o diretório dos anexos; por padrão fica ao lado do banco.
NOTES_EMBEDDING_WORKER=off ./run.sh       # desativa explicitamente a indexação semântica
```

Requisitos: Go 1.26+, Node.js 22.22.2+ e npm. No WSL, prefira manter o projeto no filesystem Linux (por exemplo, `~/projects/notes-core`) em vez de `/mnt/c/...`, pois operações de arquivos tendem a ser mais rápidas.

Para gerar a versão integrada de produção, compile o frontend e depois o backend:

```bash
cd frontend && npm ci && npm run build
cd ../backend && mkdir -p ../dist && go build -o ../dist/notes-core ./cmd/server
../dist/notes-core -db ../data/notes.db
```

A aplicação integrada fica em `http://127.0.0.1:8080`.

## Testes e regressão

- `make test` executa os testes Go (com SQLite real e migrações), os testes unitários/de integração do frontend com Vitest e o worker Rust com `Cargo.lock`.
- `make test-e2e` executa os testes críticos de navegador com Playwright contra o binário Go real, banco temporário e autenticação ativada: criação/edição/exclusão, anexos, conflitos de edição, backup com restauração em servidor limpo, migração de schema legado, reinício do servidor e regressão visual de árvore, editores e diálogos. Na primeira execução, instale o Chromium com `cd frontend && npx playwright install chromium`. Para atualizar snapshots visuais intencionalmente, rode `cd frontend && npx playwright test e2e/visual.spec.ts --update-snapshots`.
- O CI também executa `go vet ./...`, `go test -race ./...`, `npm test`, o build do frontend, os testes Playwright e a verificação da política de dependências.
- Dependências usam versões exatas, lockfiles versionados e instalação com `npm ci`/`cargo --locked`; o processo de atualização está em [`docs/DEPENDENCY-POLICY.md`](docs/DEPENDENCY-POLICY.md) e é verificado por `make check-deps`.

## Docker

O projeto pode ser executado como imagem Docker. O build é multi-stage: compila o frontend, incorpora os assets no binário Go e produz uma imagem de runtime sem Node.js nem ferramentas de compilação. São publicadas imagens para `linux/amd64` e `linux/arm64`.

### Build local

Na primeira execução, `./run.sh` gera uma senha aleatória de 256 bits e a guarda em `.run/auth.env`, com permissão `600`. O diretório inteiro `.run/` é ignorado pelo Git e pelo Docker. A senha é reutilizada nas próximas inicializações; consulte-a com `cat .run/auth.env`. Uma variável `NOTES_AUTH_PASSWORD` definida no ambiente tem precedência e também é persistida nesse arquivo local.

Para usar a imagem publicada, primeiro encerre a execução nativa do `./run.sh` (Ctrl+C), que também utiliza a porta 8080. Crie um `.env` local com a senha (mínimo de 12 bytes) e inicie:

```bash
printf 'NOTES_AUTH_PASSWORD=%s\n' 'use-uma-senha-longa-e-exclusiva' > .env
chmod 600 .env
# Opcional: sobrescreva o modelo padrão com outro artefato compatível com Model2Vec/model2vec-rs.
# EMBEDDING_MODEL=outro-usuario/outro-modelo
# EMBEDDING_MODEL_REVISION=0123456789abcdef0123456789abcdef01234567  # SHA de commit de 40 caracteres
docker compose pull
docker compose up -d
docker compose logs -f notes-core
```

O Compose usa `giovbon/notes-core:latest` por padrão (defina `NOTES_CORE_IMAGE` para outra tag, como `giovbon/notes-core:sha-COMMIT`) e `altomar-br/pititinga-1` como modelo semântico padrão. `EMBEDDING_MODEL` pode selecionar outro repositório Hugging Face compatível com Model2Vec e com o worker Rust. Na primeira carga, o worker resolve a referência `main` para um SHA imutável e grava essa revisão no SQLite; cargas seguintes usam o mesmo SHA, mesmo que o repositório publique novos pesos em `main`. `EMBEDDING_MODEL_REVISION` pode fixar explicitamente um commit SHA de 40 caracteres. Mudar `EMBEDDING_MODEL` ou essa revisão causa reindexação em segundo plano. Na primeira inicialização após a migration de revisão, embeddings antigos sem SHA conhecido são regenerados a partir das notas; o conteúdo das notas não é alterado. A aplicação ficará em `http://127.0.0.1:8080`. O Compose publica a porta somente no loopback do host e monta o volume nomeado `notes-core-data` em `/data`; banco SQLite, anexos e cache do modelo permanecem após recriar ou atualizar o container. A dimensão é lida do modelo carregado e os vetores só são comparados quando pertencem à mesma revisão e dimensão. Para parar: `docker compose down`. **Não use `docker compose down -v`** a menos que queira apagar também os dados persistentes.

O container executa como usuário não-root e falha ao iniciar sem `NOTES_AUTH_PASSWORD`. Para acesso externo, mantenha a porta interna restrita e use proxy reverso/túnel com HTTPS, conforme a seção de autenticação.

### Publicação automática no Docker Hub

O workflow `.github/workflows/docker-publish.yml` constrói a imagem em pull requests (sem publicar) e publica em todo push para `main`. No repositório GitHub, configure em **Settings → Secrets and variables → Actions**:

- `DOCKERHUB_USERNAME`: seu usuário do Docker Hub.
- `DOCKERHUB_TOKEN`: access token do Docker Hub com permissão de escrita.

Crie no Docker Hub o repositório `notes-core` na sua conta e crie um access token para o GitHub Actions. O workflow publica as tags:

- `SEU_USUARIO/notes-core:latest`
- `SEU_USUARIO/notes-core:sha-COMMIT`

Para baixar em outro host, use `docker pull SEU_USUARIO/notes-core:latest`. O nome de usuário é configurado pelos secrets; não precisa ser inserido no código.

## Autenticação e acesso pela web

O servidor continua escutando em `127.0.0.1:8080` por padrão e, nesse modo local, a autenticação é opcional. Para qualquer endereço não local (por exemplo, `0.0.0.0:8080`), o processo **recusa iniciar sem** `NOTES_AUTH_PASSWORD`.

Configure uma senha exclusiva com pelo menos 12 bytes (máximo de 1.024 bytes):

```bash
export NOTES_AUTH_PASSWORD='use-uma-senha-longa-e-exclusiva'
cd frontend && npm ci && npm run build
cd ../backend && go build -o ../dist/notes-core ./cmd/server
cd ..
./dist/notes-core -addr 127.0.0.1:8080 -db ./data/notes.db
```

A autenticação usa uma única senha compartilhada (não há contas ou permissões por usuário). O servidor deriva o verificador com PBKDF2-HMAC-SHA256 e salt aleatório; a senha não é gravada no SQLite nem nos logs. Após entrar, o navegador recebe um cookie de sessão aleatório, `HttpOnly` e `SameSite=Strict`, com validade deslizante de 12 horas. As sessões ficam em memória e são invalidadas ao reiniciar o processo. Há limite de cinco tentativas de senha por IP a cada 15 minutos, e requisições que alteram dados validam a origem.

**Para acesso remoto, use HTTPS.** A configuração recomendada é manter o Notes Core em `127.0.0.1` e publicar somente um proxy reverso (Caddy, Nginx ou túnel privado) com TLS. O proxy deve encaminhar o host original (`Host` ou `X-Forwarded-Host`) e definir `X-Forwarded-Proto: https`; assim o cookie recebe o atributo `Secure`. Cabeçalhos `X-Forwarded-*` só são aceitos quando a conexão direta vem de um proxy confiável: por padrão, apenas loopback (`127.0.0.0/8` e `::1/128`). Se o proxy chegar por outro endereço (por exemplo, o gateway da rede Docker), defina `NOTES_TRUSTED_PROXIES` com IPs ou faixas CIDR separados por vírgula (a lista substitui o padrão; inclua `127.0.0.0/8` se também houver proxy local). Para o limite de tentativas de login, o cliente é identificado pelo primeiro endereço não confiável à direita do `X-Forwarded-For`. Não publique diretamente uma porta HTTP sem TLS e não deixe a porta interna acessível fora do proxy. Se o listener for configurado em endereço não local, a senha será obrigatória, mas isso não substitui HTTPS nem firewall.

O frontend exibe a tela de entrada automaticamente. O endpoint `/api/health` permanece público para health checks; `/api/auth/status` e `/api/auth/login` são públicos por necessidade. Os demais endpoints `/api/*`, inclusive backup, exportação e downloads de anexos, exigem sessão válida.

Defina a variável no ambiente do serviço (por exemplo, em um arquivo de ambiente com permissões restritas); não coloque a senha no repositório, no histórico de comandos compartilhado ou em URLs. O `./run.sh` gera e reutiliza a senha local em `.run/auth.env`; esse arquivo também pode ser usado pelo Docker Compose.

## O que já funciona

- Criar notas na raiz ou como filhas de outra nota.
- Notas relacionadas, sugestões de tags, destinos de captura e pesquisa semântica usam embeddings locais do Pititinga-1. Um vetor normalizado por nota é atualizado em segundo plano e armazenado em FP16 no SQLite (metade dos bytes de FP32). Isso é diferente da quantização INT8 aplicada aos pesos do modelo em memória pelo worker Rust. O worker permanece ativo entre lotes e, por padrão, é descarregado após 5 minutos sem uso; **Configurações → Semântica** permite mantê-lo residente. O modelo é baixado do Hugging Face no primeiro uso e o cache fica em `~/.cache/huggingface` localmente ou em `/data/.cache/huggingface` no Docker. A primeira revisão de modelo é resolvida para um SHA de commit e persistida com a base; revisões diferentes não compartilham vetores. Ao mudar `EMBEDDING_MODEL` ou `EMBEDDING_MODEL_REVISION`, as notas são reindexadas em segundo plano. O tempo de carga depende do modelo e do cache disponível.
- Abrir e editar notas com autossalvamento após 800 ms sem digitação; o estado da gravação é indicado na barra superior. Em **Configurações → Aparência** é possível aumentar ou diminuir o tamanho do texto das notas de texto (12–28 px, padrão 16 px), aplicado somente ao corpo dessas notas.
- Controle otimista de versão: gravações baseadas em conteúdo desatualizado são rejeitadas e permitem escolher entre manter a versão local ou carregar a versão remota.
- Árvore hierárquica virtualizada: filhos carregados ao expandir, páginas adicionais buscadas perto do fim da lista e somente as linhas visíveis (com pequena margem) renderizadas no DOM. A barra lateral pode ser recolhida pelo botão no topo, é redimensionável e tanto a largura quanto o estado recolhido ficam salvos no navegador.
- Mover ramificações para outro pai por arrastar e soltar; mover para a raiz pelo alvo da seção Notas.
- Ações de hierarquia em um menu discreto por nota (nova subnota, clonar a nota selecionada, mover a nota e suas subnotas para o Limbo e desvincular a localização apenas quando a nota é clonada), com atalho de clonagem também visível na linha de destino quando há outra nota selecionada; a reordenação para cima/baixo fica nos controles da própria linha.
- Vincular a nota aberta em outro local (clone por referência, sem duplicar o conteúdo).
- Desvincular uma localização de uma nota clonada sem apagar a nota; a API impede remover a última localização e a interface só oferece a ação quando a nota tem mais de uma localização.
- Impedir ciclos na hierarquia.
- Criar, listar, editar e remover tags (nome, valor opcional e herança opcional); tags são únicas por nota sem diferenciar maiúsculas/minúsculas, a herança dos ancestrais ativos é calculada na leitura e as herdadas aparecem como somente leitura, com indicação da nota de origem em um painel de detalhes.
- Anexar, baixar e remover arquivos; o limite padrão é 16 MiB e pode ser configurado entre 1 e 1.024 MiB; cada anexo comum aparece na árvore como uma nota de arquivo independente, com visualização própria (imagens e PDFs são exibidos dentro da interface) e pode ser arrastado para qualquer outra nota ou para a raiz; conteúdos idênticos compartilham blobs SHA-256 entre notas. Em PDFs, o cabeçalho com título e metadados pode ser recolhido para ampliar o conteúdo, e o estado escolhido é lembrado no navegador.
- Links internos no editor rico: digite `[[` para abrir a lista de notas e filtrar pelo título enquanto escreve; setas navegam, Enter insere e Esc fecha. Quando o título digitado ainda não existe, o popup oferece **Criar nota** e insere o vínculo com a nova nota. Também é possível aplicar o link ao texto selecionado, e o painel de detalhes lista os **links de saída** da nota. Ao renomear uma nota, o texto dos links internos que apontam para ela é atualizado nos documentos salvos.
- Capturar páginas web como notas, com revisão antes de salvar: quando o worker semântico está disponível, a página é analisada e o diálogo sugere pastas de destino com base nas notas mais parecidas e tags usadas por elas. Se nenhuma pasta tiver correspondência relevante (ou se as sugestões estiverem indisponíveis), a nota é salva diretamente na raiz, sem criar a hierarquia `jornal/AAAA/MM/DD` nem pedir escolha de destino.
- Baixar backup ZIP consistente com snapshot SQLite e blobs ou exportação portátil Markdown com um arquivo por nota ativa, links internos, tabelas, listas e anexos.
- Excluir uma nota move a nota e todas as suas subnotas para o **Limbo**, preservando a hierarquia, atributos e anexos. O Limbo aparece como uma aba na barra lateral, com árvore expansível e restauração da nota sozinha ou da nota com toda a hierarquia. Cada nota no Limbo também oferece uma ação para exclusão definitiva manual, com confirmação, que remove a subárvore inteira e preserva blobs ainda usados por outras notas. Em **Configurações → Limbo** define-se por quantos dias as notas ficam retidas antes da exclusão definitiva (padrão: 7 dias); ao expirar, a exclusão física remove os dados relacionados, o índice FTS e os blobs sem outras referências.
- Pesquisa textual FTS5 por título e conteúdo, combinável com filtros por operador: `title:termo`, `label:nome=valor` (ou `label:nome` para presença; inclui tags herdadas), `local-label:nome=valor` (somente tags da própria nota), `parent:<id>` (filhos diretos), `in:<id>` (nota e descendentes) e valores entre aspas (`title:"termo exato"`). Documentos ricos mantêm uma projeção textual para indexação.
- Editor rico para notas de texto com parágrafos, títulos, negrito, itálico, tachado, imagens inline (botão, colagem ou arrastar e soltar), código em linha/bloco, listas, citações e linha horizontal; a barra de formatação é inline e aparece só com texto selecionado; autossalvamento e controle de conflito preservados.
- Editor de código com numeração de linhas, destaque de sintaxe para JavaScript, TypeScript, Python, Go, JSON, HTML, CSS, SQL e YAML, além de seleção manual de linguagem persistida por nota; conteúdo continua em texto simples e ocupa toda a área disponível do editor.
- Schema de documento ProseMirror v5 validado no backend, com blocos de vídeo do YouTube, timestamps clicáveis e progresso de reprodução persistido separadamente; documentos das versões anteriores continuam compatíveis.
- Paginação com limites explícitos nas listagens, metadados nos cabeçalhos e consumo paginado pelo frontend.
- Limites de tamanho para requisições e conteúdo de notas, erros JSON padronizados com ID de requisição e logs estruturados.
- SQLite em WAL, migrations versionadas e arquivos do frontend embutidos no binário.

## API inicial

| Método | Endpoint | Uso |
|---|---|---|
| GET | `/api/health` | Estado do servidor e banco (público) |
| GET | `/api/auth/status` | Estado da autenticação e sessão atual |
| POST | `/api/auth/login` | Entrar com a senha configurada |
| POST | `/api/auth/logout` | Encerrar a sessão atual |
| GET | `/api/tree` | Nós da raiz |
| GET | `/api/tree?parentId=<id>` | Filhos diretos de uma nota |
| POST | `/api/notes` | Criar nota; `parentId` opcional |
| GET | `/api/notes/{id}` | Obter nota |
| PATCH | `/api/notes/{id}` | Atualizar título/conteúdo/tipo; `expectedUpdatedAt` protege contra sobrescrita concorrente |
| PUT | `/api/notes/{id}/code-language` | Salvar a linguagem selecionada em uma nota de código |
| DELETE | `/api/notes/{id}` | Mover a nota e suas subnotas para o Limbo (exclusão lógica) |
| GET | `/api/limbo` | Listar a árvore de notas no Limbo (`parentId` opcional) |
| DELETE | `/api/limbo/{id}` | Excluir permanentemente a nota e suas subnotas, somente se estiver no Limbo |
| POST | `/api/notes/{id}/restore` | Restaurar a nota; `includeDescendants: true` restaura toda a subárvore |
| POST | `/api/branches` | Associar nota existente a outro pai (clone por referência) |
| PATCH | `/api/branches/{id}` | Mover ou reordenar uma ramificação |
| DELETE | `/api/branches/{id}` | Remover uma localização; a última é protegida com HTTP 409 |
| GET | `/api/notes/{id}/attributes` | Listar tags locais |
| GET | `/api/notes/{id}/inherited-attributes` | Listar tags herdadas dos ancestrais ativos |
| GET | `/api/notes/{id}/attachments` | Listar anexos posicionados sob a nota |
| POST | `/api/notes/{id}/attachments` | Enviar um anexo multipart no campo `file` (limite configurável; padrão 16 MiB, máximo 1.024 MiB); `usage=inline` armazena imagem PNG/JPEG/GIF/WebP inline |
| GET | `/api/attachments?parentId=<id>` | Listar anexos sob uma nota; sem `parentId`, listar os da raiz |
| PATCH | `/api/attachments/{id}` | Mover o anexo para outra nota ou para a raiz (`parentId: null`) |
| GET | `/api/attachments/{id}/download` | Baixar o conteúdo; `?inline=1` exibe PDFs e imagens inline autorizadas |
| GET | `/api/backup` | Baixar ZIP completo com snapshot SQLite, blobs e manifest |
| GET | `/api/export` | Baixar ZIP portátil com notas Markdown e blobs referenciados |
| DELETE | `/api/attachments/{id}` | Remover a referência e apagar o blob se não houver outras notas usando-o |
| POST | `/api/notes/{id}/attributes` | Criar tag (`name`, `value`, `isInheritable`) |
| PATCH | `/api/attributes/{id}` | Atualizar `name`, `value`, `isInheritable` e/ou `position` |
| DELETE | `/api/attributes/{id}` | Remover tag |
| GET | `/api/notes/{id}/backlinks` | Listar notas que apontam para esta nota |
| GET | `/api/notes/{id}/links` | Listar links de saída da nota |
| GET | `/api/search?q=<termo>` | Pesquisa FTS5 com filtros opcionais (`title:`, `label:`, `local-label:`, `parent:`, `in:`) |
| GET | `/api/notes/suggest?q=<termo>` | Sugestões de notas pelo título para links internos |

### Paginação, limites e erros

As listagens de árvore, tags locais e herdadas, backlinks, links de saída e pesquisa aceitam os parâmetros `limit` e `offset`. As respostas continuam sendo arrays JSON para manter a compatibilidade com o frontend. A paginação é informada nos cabeçalhos:

- `X-Total-Count`: quantidade total de registros que correspondem à consulta.
- `X-Limit` e `X-Offset`: tamanho e posição da página retornada.
- `X-Has-More`: indica se há outra página.

Os padrões são 100 itens por página (50 na pesquisa); o máximo é 500 itens por página e o offset máximo é 1.000.000. Exemplo: `/api/tree?parentId=<id>&limit=100&offset=100`.

Limites de entrada: corpo JSON de até 8 MiB, conteúdo individual de nota de até 4 MiB, upload de acordo com o limite configurado (padrão 16 MiB, máximo 1.024 MiB, com 1 MiB adicional para multipart), consulta de pesquisa de até 256 bytes, título de até 500 bytes, tipo de nota de até 40 bytes, nome de tag de até 200 bytes e valor de tag de até 4.000 bytes. O servidor aplica timeout de cabeçalho e prazo móvel de 60 segundos sem dados durante a leitura do corpo, sem impor duração total ao upload. JSON malformado, com campos desconhecidos ou com mais de um valor é rejeitado.

Erros seguem o envelope `{"error":{"code":"...","message":"...","requestId":"..."}}`. O mesmo identificador é enviado no cabeçalho `X-Request-ID`, facilitando relacionar a resposta com os logs. O backend emite logs estruturados em JSON no stdout, com método, caminho (sem query string), status HTTP, bytes, duração e identificador da requisição.

### Exportação e backup

A interface oferece **Exportar** e **Backup** no menu superior. As duas operações geram arquivos ZIP sob demanda:

- **Backup (/api/backup)**: contém manifest.json, um snapshot consistente em database.sqlite e todos os blobs em blobs/<prefixo>/<sha256>. O snapshot é criado com VACUUM INTO; não é uma cópia ingênua do arquivo SQLite ativo nem depende de copiar arquivos WAL.
- **Exportação (/api/export)**: contém manifest.json, um arquivo Markdown por nota ativa e os blobs referenciados. O conversor preserva parágrafos, títulos, formatação inline, links externos e internos, listas ordenadas e com marcadores, citações, blocos de código, tabelas e imagens. Anexos comuns aparecem como links relativos; imagens inline ficam no ponto em que foram inseridas. Notas e anexos pertencentes exclusivamente ao Limbo não entram nessa exportação. Não existe importador automático desse formato.

O manifest informa a versão do formato, data, caminhos, tamanhos e SHA-256 de cada arquivo incluído. A geração verifica os hashes dos blobs antes de entregar o arquivo.

#### Restaurar um backup completo

1. Encerre o Notes Core completamente.
2. Guarde uma cópia dos arquivos atuais do banco e do diretório de blobs.
3. Extraia o ZIP do backup em uma pasta temporária.
4. Substitua o arquivo SQLite configurado para a aplicação pelo database.sqlite extraído.
5. Substitua o diretório configurado em -blobs (ou blob_directory no log de inicialização) pela pasta blobs/ extraída, mantendo os subdiretórios e nomes por hash.
6. Inicie a aplicação novamente.

Use os caminhos efetivos exibidos no log de inicialização: database e blob_directory. Ao usar o binário integrado, eles também podem ser definidos com -db e -blobs. Não restaure arquivos SQLite enquanto o servidor estiver aberto. A exportação Markdown facilita leitura e conversão, mas não substitui o backup restaurável.

### Exemplo: criar nota

```json
{
  "title": "Minha nota",
  "type": "text",
  "content": "Conteúdo inicial",
  "parentId": null
}
```

`parentId: null` cria um item na raiz. Para criar uma filha, informe o ID da nota-pai.

### Exemplo: associar uma nota existente a outro pai

```json
{
  "parentId": "id-da-nota-pai",
  "childId": "id-da-nota-existente"
}
```

## Decisões importantes

1. **`notes` e `branches` são entidades distintas.** Uma nota pode ter múltiplas ramificações/pais sem duplicar seu conteúdo.
2. **A hierarquia precisa ser um DAG, não uma árvore estrita.** O backend bloqueia autorreferência e ciclos.
3. **SQLite é a fonte da verdade.** Não há uma cópia integral da base em memória.
4. **A árvore é carregada sob demanda.** A primeira consulta retorna somente filhos diretos; expandir um item faz outra consulta.
5. **Autenticação de senha única para acesso remoto.** O listener padrão continua local; endereços não locais exigem `NOTES_AUTH_PASSWORD`. Para acesso pela web, use HTTPS por proxy reverso e mantenha o backend fora da exposição direta.
6. **Conteúdo rico usa ProseMirror JSON v5.** O schema inclui blocos incorporados do YouTube e marcadores de tempo associados ao vídeo anterior; documentos v1 a v4 continuam compatíveis. A API armazena o documento e mantém uma projeção textual para pesquisa. A interface usa TipTap em notas de texto e CodeMirror em notas de código. O formato de armazenamento das notas de código continua sendo texto simples. Consulte [docs/DOCUMENT-FORMAT.md](docs/DOCUMENT-FORMAT.md) para a especificação e o contrato HTTP.

## Estrutura

```text
backend/
  cmd/server/                 entrada do servidor
  internal/database/          SQLite, migrations e acesso a dados
  internal/httpapi/            handlers HTTP e contratos JSON
  internal/web/                assets estáticos embutidos
frontend/
  src/                         aplicação SolidJS
  vite.config.ts               proxy API e build para o pacote Go
  package.json
  tsconfig.json
docs/
  ARCHITECTURE.md
  DATA-MODEL.md
  ROADMAP.md
```

## Limitações deliberadas desta primeira fundação

Ainda não há histórico de versões, importador do Trilium, importador da exportação Markdown, sincronização, criptografia em repouso, scripts, templates ou colaboração. Essas funcionalidades devem ser adicionadas depois de estabilizar o modelo de dados e os testes.


## Imagens em notas

Em notas de texto, digite `/` para abrir o menu de comandos e escolha **Inserir imagem** (também é possível digitar `/image`). A imagem é armazenada como anexo interno e inserida no conteúdo da nota; ela não aparece como arquivo separado na árvore. Colar ou arrastar uma imagem para o editor também a insere no texto.

O backend executa uma coleta de imagens inline sem referência na inicialização e diariamente. Somente uploads com mais de 24 horas são candidatos, e a rotina verifica os documentos de todas as notas existentes antes de apagar. O prazo protege imagens recém-enviadas enquanto o editor ainda persiste o documento. Blobs compartilhados por qualquer outro anexo são preservados.
