# Leitor EPUB

Core incorpora módulos do [Foliate JS](https://github.com/johnfactotum/foliate-js) para renderizar livros EPUB no navegador.

- Revisão incorporada: `78914aef4466eb960965702401634c2cb348e9b1`
- Licença do leitor: MIT (`frontend/src/vendor/foliate-js/LICENSE`). O adaptador ZIP incorporado é BSD-3-Clause (`frontend/src/vendor/foliate-js/vendor/ZIP-LICENSE`).
- Carregamento sob demanda, somente quando um anexo EPUB é aberto.
- O leitor mantém o arquivo original como anexo, sem conversão ou cópia para Markdown.
- A posição de leitura é salva localmente por identificador do anexo.

O conjunto incorporado contém o parser EPUB, paginador e componentes ZIP necessários. A função de abertura foi reduzida para EPUB/ZIP; suporte a MOBI, FB2, PDF e quadrinhos não faz parte desta integração.

## Segurança

O Foliate renderiza os capítulos em iframes com sandbox `allow-same-origin allow-scripts` para contornar uma limitação de compatibilidade do WebKit. O próprio projeto recomenda Content Security Policy para conteúdo não confiável. Core acrescenta filtros antes da renderização: desabilita scripts do manifesto, remove elementos ativos e handlers de eventos de XHTML/SVG e injeta uma CSP restritiva em capítulos HTML/XHTML. Links externos são bloqueados e recursos remotos não são permitidos pela política de conteúdo.

Mantenha os filtros ativos ao atualizar a biblioteca. A API do Foliate JS não é considerada estável pelo projeto; a integração, portanto, fixa uma revisão específica.
