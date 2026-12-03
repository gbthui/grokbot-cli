[English](../../README.md) | **Español** | [All languages](INDEX.md)

# grokbot-cli

Cliente CLI en Go que reutiliza la sesión local de escritorio de Grok Bot con sesión iniciada.

## Descripción general

`grokbot` lee las credenciales locales de una instalación de escritorio de Grok Bot con sesión iniciada para gestionar sesiones de bot en la nube desde la terminal: listar bots, crear o eliminar sesiones, enviar mensajes con adjuntos, esperar respuestas de forma asíncrona, inspeccionar y resolver widgets de opciones o tarjetas de aprobación e invocar endpoints Connect RPC del backend o del gateway del sandbox.

Las tareas se ejecutan en el host en la nube persistente Debian 13 proporcionado por Grok Bot. Consulta [DESIGN.md](../../DESIGN.md) para los límites de arquitectura y [THREAT-MODEL.md](../../THREAT-MODEL.md) para el modelo de seguridad.

## Inicio rápido

Compila e instala en una máquina con sesión iniciada en la app de escritorio Grok Bot:

```powershell
go build -o bin/grokbot.exe .
# O instalar en $GOPATH/bin
go install .
```

Verifica la sesión y la configuración de proxy, luego crea un bot temporal para enviar una tarea y elimínalo después:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Comprobación temporal"
grokbot send --agent TmpCheck --wait --timeout 180 "Verifica el directorio de trabajo actual en la nube e informa el resultado"
grokbot delete --agent TmpCheck
```

Las compilaciones `release` por defecto usan el nivel de log `warn` y solo imprimen advertencias en `stderr` para rutas de respaldo, contenido faltante, fallos de reescritura de token, respaldo de subida HTTP 403 o tiempos de espera agotados y errores en `wait`. Para compilar un binario con registro `debug` por defecto:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Comandos

| Categoría | Comando | Descripción |
| --- | --- | --- |
| Cuenta y configuración | `grokbot whoami` | Muestra el correo con sesión iniciada, el ID de equipo y la expiración del token de acceso (no despierta al host en la nube). |
| | `grokbot config [init [--force] \| path]` | Muestra la configuración activa, el idioma de pantalla, la configuración de log y los proxies resueltos; genera un archivo de configuración por defecto o imprime su ruta. |
| Estado del host | `grokbot box` | Despierta el host en la nube por defecto e inspecciona el nombre de host del gateway, el estado de ejecución y la información del clúster. |
| | `grokbot health` | Comprueba `/health` del gateway (despierta el host en la nube; sale con código `1` si no está operativo). |
| Sesiones | `grokbot agents` (alias `list`) | Lista todos los bots individuales de la cuenta actual (`*` marca la sesión seleccionada por última vez en la app de escritorio). |
| | `grokbot create <nombre> [descripción]` (alias `new`) | Crea un nuevo bot (prefiere sesiones Temporal cuando las capacidades del backend lo admiten). |
| | `grokbot delete --agent <nombre-o-id>` | Elimina el bot especificado (borra los registros del backend para sesiones Temporal; borra tanto los registros del backend como los del gateway para sesiones box). |
| Mensajería y espera | `grokbot send [--agent <nombre-o-id>] [--attach <ruta-archivo>]... [--reply-to <id-entrada> [--quote <cita>]] [--wait] [--timeout <segundos>] [<mensaje>]` | Envía un mensaje o adjuntos locales; añade `--from <bot-remitente>` (y `--to <bot-destinatario>`) para enviar entre bots (`--attach` y `--quote` no se admiten para envíos entre bots). |
| | `grokbot agent-send --from <bot-remitente> --to <bot-destinatario> [--reply-to <id-entrada>] [--wait] [--timeout <segundos>] <mensaje>` | Envía un mensaje directamente de un bot a otro. |
| | `grokbot wait [--agent <nombre-o-id>] [--nonce <nonce>] [--timeout <segundos>]` | Espera la respuesta correspondiente a `<nonce>` o al mensaje de usuario más reciente. |
| | `grokbot tail [--agent <nombre-o-id>] [--limit <cantidad>]` | Muestra las entradas recientes de la transcripción (por defecto `20`). |
| | `grokbot stop [--agent <nombre-o-id>]` | Interrumpe el turno actualmente en ejecución para el bot objetivo. |
| Aprobaciones y widgets | `grokbot pending [--agent <nombre-o-id>]` | Lista los widgets de opciones o tarjetas de aprobación pendientes. |
| | `grokbot reply [--agent <nombre-o-id>] [--entry <id-entrada>] [--wait] [--timeout <segundos>] <opción-o-texto>` | Responde a un widget de opciones pendiente (mediante índice basado en 1, etiqueta o texto personalizado si está permitido). |
| | `grokbot allow [--agent <nombre-o-id>] [--entry <id-entrada>] [--always] [--wait] [--timeout <segundos>]` | Aprueba una tarjeta pendiente de permiso de herramienta local o de revisión automática (una sola vez por defecto; `--always` aprueba acciones similares de forma permanente). |
| | `grokbot deny [--agent <nombre-o-id>] [--entry <id-entrada>] [--wait] [--timeout <segundos>]` | Deniega una solicitud de aprobación pendiente. |
| Llamadas directas | `grokbot call [--backend] <comando> [--body <JSON>] [--unsafe]` | Invoca un comando del gateway del sandbox o un RPC `GrokBotService` del backend (las escrituras y los métodos de alto riesgo requieren `--unsafe`). |

Todos los comandos aceptan los flags globales `--config <ruta>`, `--proxy <proxy>`, `--lang <idioma>`, `--debug`, `--log-level <silent|warn|debug>` y `--json` en cualquier posición respecto a los argumentos posicionales; usa `--` antes de mensajes que empiecen con `-`. `--agent` puede abreviarse como `-a`. Si se omite, la CLI selecciona el último bot elegido en la app de escritorio (o el único bot si solo existe uno); de lo contrario, sale con un error en lugar de adivinar.

## Idioma de pantalla (i18n)

La ayuda de la CLI, el texto de salida, los títulos y resúmenes de tarjetas de aprobación replicados del escritorio, los mensajes de error y los comentarios de `config init` admiten 32 idiomas: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Precedencia de resolución de idioma:

1. `--lang <idioma>`
2. Variable de entorno `GROKBOT_LANG`
3. Campo `lang` en `config.toml`
4. Idioma de pantalla del sistema operativo (comprueba las variables de entorno POSIX de configuración regional `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` en todas las plataformas; en Windows también consulta `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` salvo que se sobrescriba con `LC_ALL=C` o `POSIX`)
5. Respaldo a `en`

Notas:
- Pasar `"auto"` en `--lang`, `GROKBOT_LANG` o `config.toml` omite el resto de sobrescrituras explícitas y pasa a la detección del sistema operativo (y a `en` si la configuración regional del SO no está entre los 32 idiomas compatibles).
- Un valor de idioma explícito no válido en `--lang`, `GROKBOT_LANG` o `config.toml` devuelve un error de inmediato en lugar de usar un respaldo silencioso.
- Los textos de las tarjetas de aprobación replicados desde el escritorio de Grok Bot coinciden literalmente con las cadenas del escritorio para cada idioma.
- En tiempo de ejecución solo se cargan `en` y el catálogo del idioma activo; `grokbot config --json` indica el idioma activo y su origen bajo `"language"`.
- Los nombres de campo de `--json` y los tokens de máquina nunca cambian entre idiomas, mientras que los campos de resumen legibles por humanos como `.cards[].detail` de `pending --json` y las cadenas de error usan el idioma de pantalla activo.

## Proxy y configuración

`grokbot config init` crea `~/.grokbot/config.toml` con comentarios en el idioma de pantalla activo (consulta [config.example.toml](../../config.example.toml) y [config.example.zh-CN.toml](../../config.example.zh-CN.toml)). Los archivos de configuración se buscan en orden: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` junto al ejecutable. Las claves TOML desconocidas fallan la validación de inmediato.

`[proxy]` admite `auto` (por defecto), `fixed`, `system`, `env` y `direct`, con sobrescrituras opcionales por destino mediante `proxy.backend` (`api2.cursor.sh`) y `proxy.gateway` (gateway del sandbox devuelto por `EnsureSandBox`). El modo `auto` por defecto comprueba `proxy.url`, luego `HTTP(S)_PROXY` / `ALL_PROXY`, luego el proxy del sistema Windows y finalmente prueba puertos de proxy locales comunes (`7890`, `7897`, `10809`, `10808`), recurriendo a conexión directa si ninguno está disponible. Usa `--proxy` para sobrescrituras por comando.

## Espera asíncrona y tarjetas interactivas

Para tareas largas, envíalas de forma asíncrona con `--json` (sin `--wait`) para obtener `clientNonce` y luego ejecuta `grokbot wait --nonce <clientNonce>` más tarde o en segundo plano:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Ejecuta las pruebas y escribe el informe en /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` tiene un valor por defecto de `180` segundos y limita el tiempo total de ejecución del comando. Los tiempos de espera agotados locales o cerrar el proceso local de la CLI solo cierran el flujo de eventos sin interrumpir la ejecución remota; puedes reanudar la espera con `grokbot wait --nonce <clientNonce>`. Solo `grokbot stop` cancela la ejecución remota.

Cuando la espera devuelve `state: "needs-you"`, inspecciona los elementos pendientes con `grokbot pending --agent <nombre-o-id>`. Usa `reply` para widgets y `allow` / `deny` para tarjetas de herramientas locales y de revisión automática; los formularios de secretos, solicitudes de credenciales y tarjetas de consentimiento de reunión se gestionan en la app de escritorio Grok Bot.

## Salida, registro y códigos de salida

La salida normal y los resultados de `--json` van a `stdout`. Los avisos de espera orientados al usuario localizados y los errores van a `stderr`; los logs de diagnóstico (`obsWarn` / `obsDebug`) también van a `stderr` en inglés técnico sencillo.

- Las compilaciones release usan por defecto `warn` (imprimen advertencias solo para rutas de respaldo, contenido faltante, fallos de reescritura de credenciales, respaldo de subida HTTP 403 y tiempos de espera agotados o errores de espera).
- Pasa `--debug` o `--log-level debug` para obtener logs de solicitudes y del flujo de eventos. Combinado con `--json`, `GROKBOT_DEBUG=json` o `GROKBOT_LOG_FORMAT=json`, escribe registros JSONL en `stderr`.
- Los mensajes de log de diagnóstico (`obsDebug`, `obsWarn`) permanecen en inglés técnico sencillo en todos los idiomas para que los logs sigan siendo buscables sin sobrecarga de plantillas en tiempo de ejecución.

Códigos de salida:
- `0`: El comando tuvo éxito, o la espera terminó con `state` `"done"` o `"needs-you"` (los scripts deben comprobar `"state"` en la salida JSON).
- `1`: Error de argumento o configuración, fallo de autenticación o de red, `/health` no operativo, o espera terminada con `state` `"timeout"` o `"error"`.
- `130`: Interrumpido localmente mediante `Ctrl-C` o `SIGTERM`.

## Skills complementarias

- [skills/grokbot/SKILL.md](../../skills/grokbot/SKILL.md): Skill general para asistentes de IA que invocan `grokbot`, junto con [cli-and-rpc-reference.md](../../skills/grokbot/references/cli-and-rpc-reference.md) y [collaboration-and-artifact-patterns.md](../../skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](../../skills/grokbot-specialize/SKILL.md): Inspecciona un repositorio objetivo y genera un `.agents/grokbot.md` local del repositorio.
- [.agents/skills/change-workflow/SKILL.md](../../.agents/skills/change-workflow/SKILL.md): Lista de verificación integral de cambios y comprobaciones para este repositorio.
- [.agents/skills/deslopify/SKILL.md](../../.agents/skills/deslopify/SKILL.md): Flujo de revisión y limpieza alineado con [DESIGN.md](../../DESIGN.md), [THREAT-MODEL.md](../../THREAT-MODEL.md) y [AGENTS.md](../../AGENTS.md).

## Requisitos y convenciones

- Go `1.27.4` o superior; compatible con Windows (DPAPI y `Local State`), macOS (`/usr/bin/security` leyendo `Grok Bot Safe Storage`) y Linux (`v10` `basic_text` o `v11` `secret-tool` Secret Service), ejecutado bajo la misma cuenta del SO con sesión iniciada en Grok Bot de escritorio.
- La consulta de proxy del sistema en plataformas distintas de Windows es actualmente un stub; configura proxies mediante `HTTP(S)_PROXY`, `ALL_PROXY` o `config.toml`.
- Las reglas de texto visible, reglas de pruebas y comprobaciones previas al commit están documentadas en [AGENTS.md](../../AGENTS.md).

## Licencia y exención de responsabilidad

- Este proyecto se publica bajo la [Licencia MIT](../../LICENSE).
- `grokbot-cli` es un cliente CLI independiente y no oficial, y no está afiliado, respaldado ni patrocinado por xAI, Grok Bot ni Cursor.
- `Grok Bot`, `xAI`, `Cursor` y otros nombres de productos o servicios mencionados en este repositorio son marcas comerciales de sus respectivos propietarios. Los textos de las tarjetas de aprobación replicados de la aplicación de escritorio de Grok Bot (entradas `asar_*` en `internal/i18n/locales/`) se mantienen únicamente por compatibilidad de visualización, siguen siendo propiedad de sus respectivos titulares y no están cubiertos por la Licencia MIT.
- Esta herramienta depende de archivos de sesión locales de la aplicación de escritorio de Grok Bot y de protocolos internos que pueden cambiar sin previo aviso. Se proporciona tal cual, sin garantía; los usuarios son responsables de evaluar los términos de servicio upstream y los riesgos de compatibilidad.
