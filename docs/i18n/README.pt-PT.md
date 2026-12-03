[English](../../README.md) | **Português (Portugal)** | [All languages](INDEX.md)

# grokbot-cli

Cliente CLI em Go que reutiliza a sessão local autenticada da aplicação Grok Bot para computador.

## Visão geral

`grokbot` lê as credenciais locais de uma instalação local do Grok Bot com sessão iniciada para gerir sessões de bots na nuvem a partir do terminal: listar bots, criar ou eliminar sessões, enviar mensagens com anexos, aguardar respostas de forma assíncrona, inspecionar e resolver cartões de aprovação ou widgets de opção e invocar endpoints Connect RPC do backend ou do gateway da sandbox.

As tarefas são executadas no host na nuvem persistente com Debian 13 fornecido pelo Grok Bot. Consulte [DESIGN.md](../../DESIGN.md) para os limites de arquitetura e [THREAT-MODEL.md](../../THREAT-MODEL.md) para o modelo de segurança.

## Início rápido

Compile e instale numa máquina com sessão iniciada na aplicação Grok Bot para computador:

```powershell
go build -o bin/grokbot.exe .
# Ou instale em $GOPATH/bin
go install .
```

Verifique a sessão e as definições de proxy; depois crie um bot temporário para enviar uma tarefa e elimine-o de seguida:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Verificação temporária"
grokbot send --agent TmpCheck --wait --timeout 180 "Verifique o diretório atual do espaço de trabalho na nuvem e comunique o resultado"
grokbot delete --agent TmpCheck
```

As compilações `release` predefinidas utilizam o nível de registo `warn` e apenas imprimem avisos em `stderr` para caminhos alternativos, conteúdo em falta, falhas de gravação de tokens, envio alternativo HTTP 403 ou timeouts/erros de espera. Para compilar um binário com o nível de registo `debug` por predefinição:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Comandos

| Categoria | Comando | Descrição |
| --- | --- | --- |
| Conta e configuração | `grokbot whoami` | Mostra o e-mail com sessão iniciada, o ID da equipa e a expiração do token de acesso (não desperta o host na nuvem). |
| | `grokbot config [init [--force] \| path]` | Mostra a configuração ativa, o idioma de exibição, as definições de registo e os proxies resolvidos; gera um ficheiro de configuração predefinido ou imprime o respetivo caminho. |
| Estado do host | `grokbot box` | Desperta o host na nuvem predefinido e inspeciona o nome de host do gateway, o estado de execução e as informações do cluster. |
| | `grokbot health` | Verifica `/health` do gateway (desperta o host na nuvem; termina com o código `1` se estiver com anomalia). |
| Sessões | `grokbot agents` (alias `list`) | Lista todos os bots individuais na conta atual (`*` assinala a sessão selecionada por último na aplicação de computador). |
| | `grokbot create <nome> [descrição]` (alias `new`) | Cria um novo bot (prefere sessões Temporal quando suportado pelas capacidades do backend). |
| | `grokbot delete --agent <nome-ou-id>` | Elimina o bot especificado (limpa registos do backend para sessões Temporal; limpa registos do backend e do gateway para sessões box). |
| Mensagens e espera | `grokbot send [--agent <nome-ou-id>] [--attach <caminho>]... [--reply-to <id-da-entrada> [--quote <citação>]] [--wait] [--timeout <segundos>] [<mensagem>]` | Envia uma mensagem ou anexos locais; adicione `--from <bot-remetente>` (e `--to <bot-destinatário>`) para enviar entre bots (`--attach` e `--quote` não são suportados em envios entre bots). |
| | `grokbot agent-send --from <bot-remetente> --to <bot-destinatário> [--reply-to <id-da-entrada>] [--wait] [--timeout <segundos>] <mensagem>` | Envia uma mensagem diretamente de um bot para outro. |
| | `grokbot wait [--agent <nome-ou-id>] [--nonce <nonce>] [--timeout <segundos>]` | Aguarda a resposta correspondente a `<nonce>` ou à mensagem de utilizador mais recente. |
| | `grokbot tail [--agent <nome-ou-id>] [--limit <quantidade>]` | Mostra entradas recentes da transcrição (predefinição `20`). |
| | `grokbot stop [--agent <nome-ou-id>]` | Interrompe o turno atualmente em execução para o bot de destino. |
| Aprovações e widgets | `grokbot pending [--agent <nome-ou-id>]` | Lista widgets de opção ou cartões de aprovação pendentes. |
| | `grokbot reply [--agent <nome-ou-id>] [--entry <id-da-entrada>] [--wait] [--timeout <segundos>] <opção-ou-texto>` | Responde a um widget de opção pendente (por índice de base 1, etiqueta ou texto personalizado, se permitido). |
| | `grokbot allow [--agent <nome-ou-id>] [--entry <id-da-entrada>] [--always] [--wait] [--timeout <segundos>]` | Aprova uma permissão pendente de ferramenta local ou cartão de auto-review (apenas uma vez por predefinição; `--always` aprova ações semelhantes de forma permanente). |
| | `grokbot deny [--agent <nome-ou-id>] [--entry <id-da-entrada>] [--wait] [--timeout <segundos>]` | Recusa um pedido de aprovação pendente. |
| Chamadas diretas | `grokbot call [--backend] <comando> [--body <JSON>] [--unsafe]` | Invoca um comando do gateway da sandbox ou um RPC `GrokBotService` do backend (escritas e métodos de alto risco exigem `--unsafe`). |

Todos os comandos aceitam as opções globais `--config <caminho>`, `--proxy <proxy>`, `--lang <idioma>`, `--debug`, `--log-level <silent|warn|debug>` e `--json` em qualquer posição relativa aos argumentos posicionais; utilize `--` antes de mensagens iniciadas por `-`. `--agent` pode ser abreviado para `-a`. Quando omitido, a CLI seleciona o último bot selecionado na aplicação para computador (ou o único bot, caso exista apenas um); caso contrário, termina com erro em vez de tentar adivinhar.

## Idioma de exibição (i18n)

A ajuda da CLI, o texto de saída, os títulos e resumos de cartões de aprovação espelhados da aplicação para computador, as mensagens de erro e os comentários de `config init` suportam 32 idiomas: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Precedência de resolução do idioma:

1. `--lang <idioma>`
2. Variável de ambiente `GROKBOT_LANG`
3. Campo `lang` em `config.toml`
4. Idioma de exibição do sistema operativo (verifica as variáveis de ambiente POSIX `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` em todas as plataformas; no Windows também consulta `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`, salvo substituição por `LC_ALL=C` ou `POSIX`)
5. Recurso para `en`

Notas:
- Passar `"auto"` em `--lang`, `GROKBOT_LANG` ou `config.toml` ignora as restantes substituições explícitas e recorre à deteção do sistema operativo (e a `en` se o idioma do sistema operativo não constar nos 32 idiomas suportados).
- Um valor de idioma explícito inválido em `--lang`, `GROKBOT_LANG` ou `config.toml` devolve um erro imediatamente em vez de recorrer silenciosamente a outro idioma.
- O texto dos cartões de aprovação espelhados do Grok Bot para computador corresponde literalmente às cadeias da aplicação para computador em cada idioma.
- Apenas `en` e o catálogo do idioma ativo são carregados em tempo de execução; `grokbot config --json` indica o idioma ativo e a origem em `"language"`.
- Os nomes dos campos `--json` e os tokens de máquina nunca mudam entre idiomas, enquanto campos de resumo legíveis por humanos, como `.cards[].detail` de `pending --json` e as cadeias de erro, utilizam o idioma de exibição ativo.

## Proxy e configuração

`grokbot config init` cria `~/.grokbot/config.toml` com comentários no idioma de exibição ativo (consulte [config.example.toml](../../config.example.toml) e [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Os ficheiros de configuração são procurados por esta ordem: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` junto ao executável. Chaves TOML desconhecidas falham a validação imediatamente.

`[proxy]` suporta `auto` (predefinição), `fixed`, `system`, `env` e `direct`, com substituições opcionais por destino através de `proxy.backend` (`api2.cursor.sh`) e `proxy.gateway` (gateway da sandbox devolvido por `EnsureSandBox`). O modo predefinido `auto` verifica `proxy.url`, depois `HTTP(S)_PROXY` / `ALL_PROXY`, depois o proxy de sistema do Windows e, por fim, sonda portas de proxy locais comuns (`7890`, `7897`, `10809`, `10808`), recorrendo à ligação direta quando nenhum está disponível. Utilize `--proxy` para substituições por comando.

## Espera assíncrona e cartões interativos

Para tarefas demoradas, envie de forma assíncrona com `--json` (sem `--wait`) para obter `clientNonce` e execute depois `grokbot wait --nonce <clientNonce>` mais tarde ou em segundo plano:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Execute os testes e grave o relatório em /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` tem o valor predefinido de `180` segundos e limita o tempo total de execução do comando. Timeouts locais ou o fecho do processo local da CLI apenas encerram o fluxo de eventos sem interromper a execução remota; pode retomar a espera com `grokbot wait --nonce <clientNonce>`. Apenas `grokbot stop` cancela a execução remota.

Quando a espera devolver `state: "needs-you"`, inspecione os itens pendentes com `grokbot pending --agent <nome-ou-id>`. Utilize `reply` para widgets e `allow` / `deny` para cartões de ferramenta local e auto-review; formulários de segredos, pedidos de credenciais e cartões de consentimento de reunião são tratados na aplicação Grok Bot para computador.

## Saída, registos e códigos de saída

A saída normal e os resultados de `--json` seguem para `stdout`. Avisos de espera e erros localizados destinados ao utilizador seguem para `stderr`; os registos de diagnóstico (`obsWarn` / `obsDebug`) também seguem para `stderr` em inglês técnico simples.

- As compilações de release utilizam `warn` por predefinição (imprimindo avisos apenas para caminhos alternativos, conteúdo em falta, falhas de gravação de credenciais, envio alternativo HTTP 403 e timeouts/erros de espera).
- Passe `--debug` ou `--log-level debug` para obter registos de pedidos e do fluxo de eventos. Combinar com `--json`, `GROKBOT_DEBUG=json` ou `GROKBOT_LOG_FORMAT=json` grava registos JSONL em `stderr`.
- As mensagens de registo de diagnóstico (`obsDebug`, `obsWarn`) mantêm-se em inglês técnico simples em todos os idiomas para que os registos permaneçam pesquisáveis sem sobrecarga de formatação em tempo de execução.

Códigos de saída:
- `0`: Comando concluído com êxito, ou espera terminada com `state` `"done"` ou `"needs-you"` (os scripts devem verificar `"state"` na saída JSON).
- `1`: Erro de argumento/configuração, falha de autenticação ou de rede, `/health` com anomalia, ou espera terminada com `state` `"timeout"` ou `"error"`.
- `130`: Interrompido localmente por `Ctrl-C` ou `SIGTERM`.

## Skills complementares

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Skill geral para assistentes de IA invocarem `grokbot`, com [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) e [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Inspeciona um repositório de destino e gera um `.agents/grokbot.md` local ao repositório.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Lista de verificação completa de alterações e validações para este repositório.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Fluxo de levantamento e limpeza alinhado com [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) e [AGENTS.md](../../AGENTS.md).

## Requisitos e convenções

- Go `1.27.4` ou posterior; suporta Windows (DPAPI e `Local State`), macOS (`/usr/bin/security` a ler `Grok Bot Safe Storage`) e Linux (`v10` `basic_text` ou `v11` `secret-tool` Secret Service), executado com a mesma conta do sistema operativo com sessão iniciada no Grok Bot para computador.
- A consulta de proxy do sistema em plataformas não-Windows é atualmente um stub; configure proxies através de `HTTP(S)_PROXY`, `ALL_PROXY` ou `config.toml`.
- As regras de texto visível, regras de teste e verificações pré-commit estão documentadas em [AGENTS.md](../../AGENTS.md).

## Licença e exclusão de responsabilidade

- Este projeto é disponibilizado sob a [Licença MIT](../../LICENSE).
- `grokbot-cli` é um cliente CLI independente e não oficial, não estando afiliado, aprovado nem patrocinado por xAI, Grok Bot ou Cursor.
- `Grok Bot`, `xAI`, `Cursor` e outros nomes de produtos ou serviços referidos neste repositório são marcas registadas dos respetivos proprietários. Os textos dos cartões de aprovação espelhados da aplicação Grok Bot para computador (entradas `asar_*` em `internal/i18n/locales/`) são mantidos exclusivamente para compatibilidade de apresentação, permanecem propriedade dos respetivos titulares e não são abrangidos pela Licença MIT.
- Esta ferramenta depende de ficheiros locais de sessão do Grok Bot para computador e de protocolos internos que podem ser alterados sem aviso prévio. É fornecida tal como está, sem garantias; os utilizadores são responsáveis por avaliar os termos de serviço upstream e os riscos de compatibilidade.
