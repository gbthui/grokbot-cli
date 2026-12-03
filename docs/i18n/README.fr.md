[English](../../README.md) | **Français** | [All languages](INDEX.md)

# grokbot-cli

Client CLI en Go réutilisant la session locale connectée de l'application de bureau Grok Bot.

## Aperçu

`grokbot` lit les identifiants locaux d'une installation de bureau Grok Bot connectée pour gérer les sessions de bot cloud depuis le terminal : lister les bots, créer ou supprimer des sessions, envoyer des messages avec pièces jointes, attendre les réponses de façon asynchrone, inspecter et traiter les widgets d'options ou cartes d'approbation, et appeler les points de terminaison Connect RPC du backend ou ceux de la passerelle sandbox.

Les tâches s'exécutent sur l'hôte cloud persistant Debian 13 fourni par Grok Bot. Voir [DESIGN.md](../../DESIGN.md) pour les limites d'architecture et [THREAT-MODEL.md](../../THREAT-MODEL.md) pour le modèle de sécurité.

## Démarrage rapide

Compilez et installez sur une machine connectée à l'application de bureau Grok Bot :

```powershell
go build -o bin/grokbot.exe .
# Ou installer dans $GOPATH/bin
go install .
```

Vérifiez votre session et vos paramètres proxy, puis créez un bot temporaire pour envoyer une tâche et supprimez-le ensuite :

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Vérification temporaire"
grokbot send --agent TmpCheck --wait --timeout 180 "Vérifie le répertoire de travail cloud actuel et indique le résultat"
grokbot delete --agent TmpCheck
```

Par défaut, les builds `release` utilisent le niveau de log `warn` et n'écrivent des avertissements sur `stderr` que pour les chemins de repli, les contenus manquants, les échecs de réécriture de jeton, le repli de téléversement HTTP 403 ou les délais d'attente et erreurs de `wait`. Pour compiler un binaire activant la journalisation `debug` par défaut :

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Commandes

| Catégorie | Commande | Description |
| --- | --- | --- |
| Compte et configuration | `grokbot whoami` | Affiche l'adresse e-mail connectée, l'ID d'équipe et l'expiration du jeton d'accès (ne réveille pas l'hôte cloud). |
| | `grokbot config [init [--force] \| path]` | Affiche la configuration active, la langue d'affichage, les réglages de journalisation et les proxys résolus ; génère un fichier de configuration par défaut ou affiche son chemin. |
| État de l'hôte | `grokbot box` | Réveille l'hôte cloud par défaut et inspecte le nom d'hôte de la passerelle, l'état d'exécution et les informations du cluster. |
| | `grokbot health` | Vérifie `/health` de la passerelle (réveille l'hôte cloud ; quitte avec le code `1` en cas de défaillance). |
| Sessions | `grokbot agents` (alias `list`) | Liste tous les bots individuels du compte actuel (`*` marque la dernière session sélectionnée dans l'application de bureau). |
| | `grokbot create <nom> [description]` (alias `new`) | Crée un nouveau bot (privilégie les sessions Temporal lorsque les capacités du backend le prennent en charge). |
| | `grokbot delete --agent <nom-ou-id>` | Supprime le bot spécifié (efface les enregistrements du backend pour les sessions Temporal ; efface les enregistrements du backend et de la passerelle pour les sessions box). |
| Messagerie et attente | `grokbot send [--agent <nom-ou-id>] [--attach <chemin-fichier>]... [--reply-to <id-entrée> [--quote <citation>]] [--wait] [--timeout <secondes>] [<message>]` | Envoie un message ou des pièces jointes locales ; ajoutez `--from <bot-expéditeur>` (et `--to <bot-destinataire>`) pour envoyer entre bots (`--attach` et `--quote` ne sont pas pris en charge pour les envois entre bots). |
| | `grokbot agent-send --from <bot-expéditeur> --to <bot-destinataire> [--reply-to <id-entrée>] [--wait] [--timeout <secondes>] <message>` | Envoie un message directement d'un bot à un autre. |
| | `grokbot wait [--agent <nom-ou-id>] [--nonce <nonce>] [--timeout <secondes>]` | Attend la réponse correspondant à `<nonce>` ou au message utilisateur le plus récent. |
| | `grokbot tail [--agent <nom-ou-id>] [--limit <nombre>]` | Affiche les entrées récentes de la transcription (`20` par défaut). |
| | `grokbot stop [--agent <nom-ou-id>]` | Interrompt le tour en cours d'exécution pour le bot cible. |
| Approbations et widgets | `grokbot pending [--agent <nom-ou-id>]` | Liste les widgets d'options ou cartes d'approbation en attente. |
| | `grokbot reply [--agent <nom-ou-id>] [--entry <id-entrée>] [--wait] [--timeout <secondes>] <option-ou-texte>` | Répond à un widget d'options en attente (par index basé sur 1, libellé ou texte personnalisé si autorisé). |
| | `grokbot allow [--agent <nom-ou-id>] [--entry <id-entrée>] [--always] [--wait] [--timeout <secondes>]` | Approuve une carte en attente d'autorisation d'outil local ou de vérification automatique (une seule fois par défaut ; `--always` autorise durablement les actions similaires). |
| | `grokbot deny [--agent <nom-ou-id>] [--entry <id-entrée>] [--wait] [--timeout <secondes>]` | Refuse une demande d'approbation en attente. |
| Appels bruts | `grokbot call [--backend] <commande> [--body <JSON>] [--unsafe]` | Appelle une commande de la passerelle sandbox ou un RPC `GrokBotService` du backend (les écritures et méthodes à haut risque nécessitent `--unsafe`). |

Toutes les commandes acceptent les indicateurs globaux `--config <chemin>`, `--proxy <proxy>`, `--lang <langue>`, `--debug`, `--log-level <silent|warn|debug>` et `--json` à n'importe quelle position par rapport aux arguments positionnels ; utilisez `--` avant les messages commençant par `-`. `--agent` peut être abrégé en `-a`. S'il est omis, la CLI sélectionne le dernier bot sélectionné dans l'application de bureau (ou le seul bot s'il n'en existe qu'un) ; sinon elle quitte avec une erreur plutôt que de deviner.

## Langue d'affichage (i18n)

L'aide CLI, le texte de sortie, les titres et résumés de cartes d'approbation reflétés depuis le bureau, les messages d'erreur et les commentaires de `config init` prennent en charge 32 langues : `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Ordre de priorité de résolution de la langue :

1. `--lang <langue>`
2. Variable d'environnement `GROKBOT_LANG`
3. Champ `lang` dans `config.toml`
4. Langue d'affichage du système d'exploitation (vérifie les variables d'environnement POSIX `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` sur toutes les plateformes ; sous Windows, interroge également `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` sauf substitution par `LC_ALL=C` ou `POSIX`)
5. Repli sur `en`

Notes :
- Passer `"auto"` dans `--lang`, `GROKBOT_LANG` ou `config.toml` ignore les autres substitutions explicites et revient à la détection du système d'exploitation (et à `en` si la locale du système ne figure pas parmi les 32 langues prises en charge).
- Une valeur de langue explicite invalide dans `--lang`, `GROKBOT_LANG` ou `config.toml` renvoie immédiatement une erreur au lieu d'un repli silencieux.
- Les libellés des cartes d'approbation reflétés depuis l'application de bureau Grok Bot correspondent exactement aux chaînes de l'application de bureau pour chaque langue.
- Seuls `en` et le catalogue de la langue active sont chargés à l'exécution ; `grokbot config --json` signale la langue active et sa source sous `"language"`.
- Les noms de champs `--json` et les jetons machine ne changent jamais d'une langue à l'autre, tandis que les champs de résumé lisibles tels que `.cards[].detail` de `pending --json` et les messages d'erreur utilisent la langue d'affichage active.

## Proxy et configuration

`grokbot config init` crée `~/.grokbot/config.toml` avec des commentaires dans la langue d'affichage active (voir [config.example.toml](../../config.example.toml) et [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Les fichiers de configuration sont recherchés dans l'ordre : `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` à côté de l'exécutable. Les clés TOML inconnues échouent immédiatement à la validation.

`[proxy]` prend en charge `auto` (par défaut), `fixed`, `system`, `env` et `direct`, avec des substitutions par cible optionnelles via `proxy.backend` (`api2.cursor.sh`) et `proxy.gateway` (passerelle sandbox renvoyée par `EnsureSandBox`). Le mode `auto` par défaut vérifie `proxy.url`, puis `HTTP(S)_PROXY` / `ALL_PROXY`, puis le proxy système Windows, et sonde enfin les ports proxy locaux courants (`7890`, `7897`, `10809`, `10808`), avec repli sur une connexion directe si aucun n'est disponible. Utilisez `--proxy` pour les substitutions par commande.

## Attente asynchrone et cartes interactives

Pour les tâches longues, envoyez la demande de façon asynchrone avec `--json` (sans `--wait`) afin d'obtenir `clientNonce`, puis exécutez `grokbot wait --nonce <clientNonce>` plus tard ou en arrière-plan :

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Exécute les tests et écris le rapport dans /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` vaut `180` secondes par défaut et borne le temps total d'exécution de la commande. Les dépassements de délai locaux ou la fermeture du processus CLI local ferment uniquement le flux d'événements sans interrompre l'exécution distante ; vous pouvez reprendre l'attente avec `grokbot wait --nonce <clientNonce>`. Seul `grokbot stop` annule l'exécution distante.

Lorsque `wait` renvoie `state: "needs-you"`, inspectez les éléments en attente avec `grokbot pending --agent <nom-ou-id>`. Utilisez `reply` pour les widgets et `allow` / `deny` pour les cartes d'outil local et de vérification automatique ; les formulaires de secrets, demandes d'identifiants et cartes de consentement de réunion sont traités dans l'application de bureau Grok Bot.

## Sortie, journalisation et codes de sortie

La sortie normale et les résultats `--json` sont écrits sur `stdout`. Les avis d'attente localisés destinés à l'utilisateur et les erreurs sont écrits sur `stderr` ; les logs de diagnostic (`obsWarn` / `obsDebug`) sont également écrits sur `stderr` en anglais technique simple.

- Les builds release utilisent `warn` par défaut (n'affichant des avertissements que pour les chemins de repli, le contenu manquant, les échecs de réécriture des identifiants, le repli de téléversement HTTP 403 et les dépassements de délai ou erreurs d'attente).
- Passez `--debug` ou `--log-level debug` pour obtenir les logs de requêtes et de flux d'événements. Combiné à `--json`, `GROKBOT_DEBUG=json` ou `GROKBOT_LOG_FORMAT=json`, des enregistrements JSONL sont écrits sur `stderr`.
- Les messages de log de diagnostic (`obsDebug`, `obsWarn`) restent en anglais technique simple dans toutes les langues afin que les logs restent exploitables par recherche sans surcharge de modèles à l'exécution.

Codes de sortie :
- `0` : La commande a réussi, ou l'attente s'est terminée avec `state` `"done"` ou `"needs-you"` (les scripts doivent vérifier `"state"` dans la sortie JSON).
- `1` : Erreur d'argument ou de configuration, échec d'authentification ou réseau, `/health` défaillant, ou attente terminée avec `state` `"timeout"` ou `"error"`.
- `130` : Interrompu localement par `Ctrl-C` ou `SIGTERM`.

## Skills complémentaires

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md) : Skill général pour les assistants IA invoquant `grokbot`, avec [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) et [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md) : Inspecter un dépôt cible et générer un `.agents/grokbot.md` local au dépôt.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md) : Liste de contrôle de modification et de vérification de bout en bout pour ce dépôt.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md) : Procédure d'analyse et de nettoyage alignée sur [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) et [AGENTS.md](../../AGENTS.md).

## Prérequis et conventions

- Go `1.27.4` ou ultérieur ; prend en charge Windows (DPAPI et `Local State`), macOS (`/usr/bin/security` lisant `Grok Bot Safe Storage`) et Linux (`v10` `basic_text` ou `v11` `secret-tool` Secret Service), exécuté sous le même compte système connecté à l'application de bureau Grok Bot.
- La recherche de proxy système sur les plateformes autres que Windows est actuellement un stub ; configurez les proxys via `HTTP(S)_PROXY`, `ALL_PROXY` ou `config.toml`.
- Les règles de texte visible, les règles de test et les vérifications avant commit sont documentées dans [AGENTS.md](../../AGENTS.md).

## Licence et avertissement

- Ce projet est publié sous [licence MIT](../../LICENSE).
- `grokbot-cli` est un client CLI indépendant et non officiel qui n'est ni affilié à, ni approuvé, ni parrainé par xAI, Grok Bot ou Cursor.
- `Grok Bot`, `xAI`, `Cursor` et les autres noms de produits ou de services mentionnés dans ce dépôt sont des marques de leurs propriétaires respectifs. Les libellés des cartes d'approbation repris de l'application de bureau Grok Bot (entrées `asar_*` dans `internal/i18n/locales/`) sont conservés uniquement pour la compatibilité d'affichage, restent la propriété de leurs titulaires respectifs et ne sont pas couverts par la licence MIT.
- Cet outil repose sur les fichiers de session locaux de l'application de bureau Grok Bot et sur des protocoles internes susceptibles de changer sans préavis. Il est fourni tel quel, sans garantie ; il appartient aux utilisateurs d'évaluer les conditions d'utilisation des services en amont et les risques de compatibilité.
