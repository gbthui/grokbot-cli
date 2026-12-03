[English](../../README.md) | **Português (Brasil)** | [All languages](INDEX.md)

# grokbot-cli

Cliente CLI em Go que reutiliza a sessão local autenticada do Grok Bot desktop.

## Visão geral

`grokbot` lê as credenciais locais de uma instalação autenticada do Grok Bot desktop para gerenciar sessões de bots na nuvem pelo terminal: listar bots, criar ou excluir sessões, enviar mensagens com anexos, aguardar respostas de forma assíncrona, inspecionar e resolver cartões de aprovação ou widgets de opção e chamar endpoints Connect RPC do backend ou do gateway do sandbox.

As tarefas são executadas no host na nuvem persistente com Debian 13 fornecido pelo Grok Bot. Consulte [DESIGN.md](../../DESIGN.md) para os limites de arquitetura e [THREAT-MODEL.md](../../THREAT-MODEL.md) para o modelo de segurança.

## Início rápido

Compile e instale em uma máquina autenticada no aplicativo Grok Bot desktop:

```powershell
go build -o bin/grokbot.exe .
# Ou instale em $GOPATH/bin
go install .
```

Verifique sua sessão e as configurações de proxy; em seguida, crie um bot temporário para enviar uma tarefa e exclua-o depois:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Verificação temporária"
grokbot send --agent TmpCheck --wait --timeout 180 "Verifique o diretório atual do espaço de trabalho na nuvem e informe o resultado"
grokbot delete --agent TmpCheck
```

Builds `release` padrão usam o nível de log `warn` e imprimem avisos em `stderr` apenas para caminhos de fallback, conteúdo ausente, falhas de gravação de token, fallback de envio HTTP 403 ou timeouts/erros de espera. Para compilar um binário que usa o nível de log `debug` por padrão:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Comandos

| Categoria | Comando | Descrição |
| --- | --- | --- |
| Conta e configuração | `grokbot whoami` | Exibe o e-mail autenticado, o ID da equipe e a expiração do token de acesso (não acorda o host na nuvem). |
| | `grokbot config [init [--force] \| path]` | Exibe a configuração ativa, idioma de exibição, configurações de log e proxies resolvidos; gera um arquivo de configuração padrão ou imprime seu caminho. |
| Status do host | `grokbot box` | Acorda o host na nuvem padrão e inspeciona o nome de host do gateway, o estado de execução e as informações do cluster. |
| | `grokbot health` | Verifica `/health` do gateway (acorda o host na nuvem; encerra com código `1` se não estiver íntegro). |
| Sessões | `grokbot agents` (alias `list`) | Lista todos os bots individuais da conta atual (`*` marca a sessão selecionada por último no aplicativo desktop). |
| | `grokbot create <nome> [descrição]` (alias `new`) | Cria um novo bot (prefere sessões Temporal quando houver suporte nas capacidades do backend). |
| | `grokbot delete --agent <nome-ou-id>` | Exclui o bot especificado (limpa registros do backend para sessões Temporal; limpa registros do backend e do gateway para sessões box). |
| Mensagens e espera | `grokbot send [--agent <nome-ou-id>] [--attach <caminho>]... [--reply-to <id-da-entrada> [--quote <citação>]] [--wait] [--timeout <segundos>] [<mensagem>]` | Envia uma mensagem ou anexos locais; adicione `--from <bot-remetente>` (e `--to <bot-destinatário>`) para enviar entre bots (`--attach` e `--quote` não são suportados em envios entre bots). |
| | `grokbot agent-send --from <bot-remetente> --to <bot-destinatário> [--reply-to <id-da-entrada>] [--wait] [--timeout <segundos>] <mensagem>` | Envia uma mensagem diretamente de um bot para outro. |
| | `grokbot wait [--agent <nome-ou-id>] [--nonce <nonce>] [--timeout <segundos>]` | Aguarda a resposta correspondente a `<nonce>` ou à mensagem de usuário mais recente. |
| | `grokbot tail [--agent <nome-ou-id>] [--limit <quantidade>]` | Exibe entradas recentes da transcrição (padrão `20`). |
| | `grokbot stop [--agent <nome-ou-id>]` | Interrompe o turno em execução no momento para o bot de destino. |
| Aprovações e widgets | `grokbot pending [--agent <nome-ou-id>]` | Lista widgets de opção ou cartões de aprovação pendentes. |
| | `grokbot reply [--agent <nome-ou-id>] [--entry <id-da-entrada>] [--wait] [--timeout <segundos>] <opção-ou-texto>` | Responde a um widget de opção pendente (por índice baseado em 1, rótulo ou texto personalizado, se permitido). |
| | `grokbot allow [--agent <nome-ou-id>] [--entry <id-da-entrada>] [--always] [--wait] [--timeout <segundos>]` | Aprova uma permissão pendente de ferramenta local ou cartão de auto-review (apenas uma vez por padrão; `--always` aprova ações semelhantes permanentemente). |
| | `grokbot deny [--agent <nome-ou-id>] [--entry <id-da-entrada>] [--wait] [--timeout <segundos>]` | Recusa uma solicitação de aprovação pendente. |
| Chamadas diretas | `grokbot call [--backend] <comando> [--body <JSON>] [--unsafe]` | Chama um comando do gateway do sandbox ou um RPC `GrokBotService` do backend (gravações e métodos de alto risco exigem `--unsafe`). |

Todos os comandos aceitam as flags globais `--config <caminho>`, `--proxy <proxy>`, `--lang <idioma>`, `--debug`, `--log-level <silent|warn|debug>` e `--json` em qualquer posição em relação aos argumentos posicionais; use `--` antes de mensagens iniciadas com `-`. `--agent` pode ser abreviado para `-a`. Quando omitido, a CLI seleciona o último bot selecionado no aplicativo desktop (ou o único bot, se houver apenas um); caso contrário, encerra com erro em vez de adivinhar.

## Idioma de exibição (i18n)

A ajuda da CLI, o texto de saída, os títulos e resumos de cartões de aprovação espelhados do desktop, as mensagens de erro e os comentários de `config init` oferecem suporte a 32 idiomas: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Precedência de resolução de idioma:

1. `--lang <idioma>`
2. Variável de ambiente `GROKBOT_LANG`
3. Campo `lang` em `config.toml`
4. Idioma de exibição do sistema operacional (verifica as variáveis de ambiente POSIX `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` em todas as plataformas; no Windows também consulta `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName`, salvo se sobrescrito por `LC_ALL=C` ou `POSIX`)
5. Fallback para `en`

Observações:
- Passar `"auto"` em `--lang`, `GROKBOT_LANG` ou `config.toml` ignora as demais sobrescritas explícitas e recorre à detecção do sistema operacional (e a `en` se o idioma do sistema operacional não estiver entre os 32 idiomas suportados).
- Um valor de idioma explícito inválido em `--lang`, `GROKBOT_LANG` ou `config.toml` retorna erro imediatamente em vez de fazer fallback silencioso.
- Os textos de cartões de aprovação espelhados do Grok Bot desktop correspondem exatamente às strings do aplicativo desktop em cada idioma.
- Apenas `en` e o catálogo do idioma ativo são carregados em tempo de execução; `grokbot config --json` informa o idioma ativo e sua origem em `"language"`.
- Os nomes de campos `--json` e os tokens de máquina nunca mudam entre idiomas, enquanto campos de resumo legíveis por humanos, como `.cards[].detail` de `pending --json` e as strings de erro, usam o idioma de exibição ativo.

## Proxy e configuração

`grokbot config init` cria `~/.grokbot/config.toml` com comentários no idioma de exibição ativo (consulte [config.example.toml](../../config.example.toml) e [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Os arquivos de configuração são procurados na ordem: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` ao lado do executável. Chaves TOML desconhecidas falham na validação imediatamente.

`[proxy]` oferece suporte a `auto` (padrão), `fixed`, `system`, `env` e `direct`, com sobrescritas opcionais por destino via `proxy.backend` (`api2.cursor.sh`) e `proxy.gateway` (gateway do sandbox retornado por `EnsureSandBox`). O modo padrão `auto` verifica `proxy.url`, depois `HTTP(S)_PROXY` / `ALL_PROXY`, depois o proxy do sistema Windows e, por fim, testa portas de proxy locais comuns (`7890`, `7897`, `10809`, `10808`), recorrendo à conexão direta quando nenhum está disponível. Use `--proxy` para sobrescritas por comando.

## Espera assíncrona e cartões interativos

Para tarefas demoradas, envie de forma assíncrona com `--json` (sem `--wait`) para obter `clientNonce` e execute `grokbot wait --nonce <clientNonce>` mais tarde ou em segundo plano:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Execute os testes e grave o relatório em /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` tem padrão de `180` segundos e limita o tempo total de execução do comando. Timeouts locais ou o fechamento do processo local da CLI apenas encerram o fluxo de eventos sem interromper a execução remota; você pode retomar a espera com `grokbot wait --nonce <clientNonce>`. Apenas `grokbot stop` cancela a execução remota.

Quando a espera retornar `state: "needs-you"`, inspecione os itens pendentes com `grokbot pending --agent <nome-ou-id>`. Use `reply` para widgets e `allow` / `deny` para cartões de ferramenta local e auto-review; formulários de segredos, solicitações de credenciais e cartões de consentimento de reunião são tratados no aplicativo Grok Bot desktop.

## Saída, logs e códigos de saída

A saída normal e os resultados de `--json` vão para `stdout`. Avisos de espera e erros localizados voltados ao usuário vão para `stderr`; logs de diagnóstico (`obsWarn` / `obsDebug`) também vão para `stderr` em inglês técnico simples.

- Builds de release têm padrão `warn` (imprimindo avisos apenas para caminhos de fallback, conteúdo ausente, falhas de gravação de credenciais, fallback de envio HTTP 403 e timeouts/erros de espera).
- Passe `--debug` ou `--log-level debug` para obter logs de requisições e do fluxo de eventos. Combinar com `--json`, `GROKBOT_DEBUG=json` ou `GROKBOT_LOG_FORMAT=json` grava registros JSONL em `stderr`.
- As mensagens de log de diagnóstico (`obsDebug`, `obsWarn`) permanecem em inglês técnico simples em todos os idiomas para que os logs continuem pesquisáveis sem sobrecarga de formatação em tempo de execução.

Códigos de saída:
- `0`: Comando concluído com sucesso, ou espera finalizada com `state` `"done"` ou `"needs-you"` (scripts devem verificar `"state"` na saída JSON).
- `1`: Erro de argumento/configuração, falha de autenticação ou de rede, `/health` não íntegro, ou espera finalizada com `state` `"timeout"` ou `"error"`.
- `130`: Interrompido localmente por `Ctrl-C` ou `SIGTERM`.

## Skills complementares

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Skill geral para assistentes de IA chamarem `grokbot`, com [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) e [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Inspeciona um repositório de destino e gera um `.agents/grokbot.md` local ao repositório.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Lista de verificação completa de alterações e verificações para este repositório.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Fluxo de levantamento e limpeza alinhado com [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) e [AGENTS.md](../../AGENTS.md).

## Requisitos e convenções

- Go `1.27.4` ou posterior; oferece suporte a Windows (DPAPI e `Local State`), macOS (`/usr/bin/security` lendo `Grok Bot Safe Storage`) e Linux (`v10` `basic_text` ou `v11` `secret-tool` Secret Service), executado com a mesma conta do sistema operacional autenticada no Grok Bot desktop.
- A consulta de proxy do sistema em plataformas não-Windows é atualmente um stub; configure proxies via `HTTP(S)_PROXY`, `ALL_PROXY` ou `config.toml`.
- As regras de texto visível, regras de teste e verificações pré-commit estão documentadas em [AGENTS.md](../../AGENTS.md).

## Licença e isenção de responsabilidade

- Este projeto é distribuído sob a [Licença MIT](../../LICENSE).
- `grokbot-cli` é um cliente CLI independente e não oficial, sem afiliação, endosso ou patrocínio de xAI, Grok Bot ou Cursor.
- `Grok Bot`, `xAI`, `Cursor` e outros nomes de produtos ou serviços mencionados neste repositório são marcas registradas de seus respectivos proprietários. Os textos dos cartões de aprovação espelhados do aplicativo Grok Bot desktop (entradas `asar_*` em `internal/i18n/locales/`) são mantidos exclusivamente para compatibilidade de exibição, permanecem propriedade de seus respectivos titulares e não são cobertos pela Licença MIT.
- Esta ferramenta depende de arquivos locais de sessão do Grok Bot desktop e de protocolos internos que podem mudar sem aviso prévio. Ela é fornecida no estado em que se encontra, sem garantia; os usuários são responsáveis por avaliar os termos de serviço upstream e os riscos de compatibilidade.
