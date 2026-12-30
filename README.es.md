# t3osps4

Convierte una PS4 que ya arranca Linux en un pequeño servidor de casa para agentes de programación. T3 Code y Claude Code funcionan en la consola, y yo los uso desde el móvil.

**No es oficial.** No tiene relación con T3 Tools ni con Sony, que ni lo avalan ni lo mantienen. Usa partes de [t3os](https://github.com/pingdotgg/t3os) sobre Ubuntu. No es t3os. Los problemas que tengas con esto se cuentan aquí, no a T3 Tools.

**Hace falta una PS4 que ya arranque Ubuntu 26.04.** Aquí no hay jailbreak ni nada que ponga Linux en la consola.

*[In English](README.md)*

## Qué hay de verdad

- En mi consola, una PS4: Ubuntu 26.04, T3 Code 0.1.18 y Claude Code. La enlacé una vez y desde entonces la uso con el móvil, en casa y fuera. La luz se apaga desde el móvil: lo he visto con mis ojos.
- En la PS4 trabajan los agentes, no los modelos de IA. Los modelos están en la nube y van con tu propia cuenta.
- El panel, las pantallas de los agentes y los ajustes de velocidad salen de lo que tengo montado, limpios, con otros nombres y traducidos. El instalador y el candado de discos son nuevos. **Esta versión todavía no se ha probado en ninguna PS4.** Las cuatro partes se han instalado, usado y quitado, con reinicios por medio, en una máquina virtual con Ubuntu 26.04. Tenía un procesador ARM, así que los programas para el procesador de la PS4 no se han ejecutado ahí. El vigilante del ventilador, que va en `panel`, llegó después, y esta versión solo se ha ejecutado en las pruebas automáticas, con una consola inventada. [Qué se probó](docs/compatibility.md#on-a-virtual-machine) (en inglés).
- La página de estadísticas también sale de mi consola. Allí es un programa aparte, en Python; aquí está escrita de nuevo en Go, dentro del panel. **Esta versión todavía no se ha probado en ninguna PS4.** Se ha probado en la máquina virtual, que no tiene gráfica ni sensor de temperatura; esas dos cosas solo se han probado con una consola inventada.
- La película es una animación de lo que hace mi propia consola. Las estadísticas que salen son una grabación de mi consola y un plano lo renderizó ella; las demás pantallas están dibujadas. Las fotos llegan a la carpeta compartida desde la app Archivos del móvil, no desde el panel. El escritorio, Blender con la gráfica de la PS4 y Jellyfin, que pone las pelis, no están en este repositorio.
- Es la versión 0.1. Un problema de seguridad [queda abierto a propósito](SECURITY.md#what-stays-open-on-purpose) (en inglés): con la parte `agents`, un agente que trabaja en un entorno aislado puede salir de él. Por eso el instalador pregunta antes de ponerla.

## Qué lleva

| Parte | Para qué sirve |
|---|---|
| `guard` | Deja en solo lectura todos los discos que no sean el de este Linux, menos las memorias USB extraíbles, para que un `dd` o un `mkfs` equivocado falle. Evita accidentes; a root no lo para. Si Linux está en un fichero dentro del disco de la PlayStation (el método interno de la guía), la partición de los juegos sigue abierta a escritura. Probado en los discos de una máquina virtual, no en el de una PS4 |
| `panel` | Una página para el móvil: apagar la luz o cambiarla de color, ventilador, espacio, memoria, temperatura, reiniciar los servicios, apagar la consola y volver a PlayStation. Otra página enseña las estadísticas en directo: procesador, gráfica, temperatura, memoria, red, disco y programas. Además, un menú con código QR en la tele y una carpeta compartida. Si se acaba la memoria o el chip se calienta demasiado, un vigilante pone el ventilador al máximo; [no evita el cuelgue](docs/how-it-works.md#the-panel). En español y en inglés |
| `agents` | Piezas de t3os: una pantalla propia para cada sesión de un agente y las herramientas para manejarla. También Google Chrome, Claude Code y Codex; estos dos se actualizan solos cada hora |
| `tuning` | Ajustes de memoria y prioridades, con [lo que hicieron en mi consola](tuning/README.md). En la tuya puede que no se note nada |

Cada parte se pone y se quita por separado. La única excepción: `agents` siempre trae `guard`.

## Antes de empezar

1. **Una PS4 que admita jailbreak.** La [guía de la comunidad](https://dionkill.github.io/ps4-linux-tutorial/) cubre del firmware 5.05 al 14.02. Para la 14.04 y la 14.05 han salido jailbreaks públicos en diciembre de 2026, y el de la 14.05 tiene solo unos días. Mira [la lista](docs/compatibility.md#firmware) antes de comprar una de segunda mano, y no actualices la consola.
2. **Que tenga Linux, y que sea Ubuntu 26.04.** La guía explica el kernel, el arranque y otras distribuciones, pero no trae un Ubuntu preparado. Su página para [llevar la tuya](https://dionkill.github.io/ps4-linux-tutorial/distrodiy) avisa de que es para gente con experiencia. Es lo más difícil de todo, y aquí no está resuelto. Las piezas públicas que usé yo están en [What mine is made of](docs/compatibility.md#what-mine-is-made-of) (en inglés).
3. **Un teclado**, red y una cuenta en ese Ubuntu que pueda usar `sudo`.
4. **Una cuenta o una suscripción para el agente**, como Claude Code. No está incluida en los precios de abajo.

Y copia antes tus partidas a otro sitio.

## Instalación

En la consola:

```bash
git clone https://github.com/htsecurity/t3osps4
cd t3osps4
cp config.example config
nano config                     # tu usuario, y PS4_LANGUAGE=es, PS4_KEYBOARD=es, PS4_TIMEZONE=Europe/Madrid
./install.sh plan               # todo lo que tocaría. No cambia nada
sudo ./install.sh install guard panel
sudo ps4-code                   # un código y un enlace. Úsalo antes de diez minutos; ese móvil entra durante 12 horas como mucho
```

El instalador solo habla inglés. El panel, la tele y las órdenes `ps4-*`, salvo `ps4-disk-guard`, también español.

Si Linux está en un fichero dentro de un disco, `plan` también necesita `sudo`: solo root puede ver en qué disco está ese fichero.

La parte `agents` instala Claude Code, Codex y Google Chrome, y le da a cada agente una pantalla propia. **Con ella, un agente que trabaja en un entorno aislado puede salir de él**, así que el instalador pide antes que escribas «yes». Lee [SECURITY.md](SECURITY.md) y después:

```bash
sudo ./install.sh install agents
```

Sin esa parte, instala tú [Claude Code](https://code.claude.com/docs/en/overview): T3 Code necesita un agente. Después, en los dos casos:

1. Inicia sesión con el agente en la consola: ejecuta `claude` y sigue lo que te diga.
2. Instala T3 Code, que va aparte: [sus instrucciones](https://github.com/pingdotgg/t3code/blob/main/docs/user/install.md).
3. Enlázalo con [T3 Connect](https://github.com/pingdotgg/t3code/blob/main/docs/user/remote-access.md) para usarlo desde el móvil.

Para quitar una parte: `sudo ./install.sh remove panel`. Vuelven los ficheros que había antes. Los paquetes de Ubuntu, Chrome, Claude Code, Codex y tus cosas se quedan. Si Ubuntu había copiado algún ajuste en sus ficheros de arranque, el instalador te dice la orden que lo quita.

Si no es una PS4 con Ubuntu 26.04, el instalador se niega a instalar, salvo que añadas `--force-test`.

## Lo que no va bien

- **No arranca sola.** Si se va la luz o se reinicia, vuelve a ser una PlayStation. Alguien tiene que abrir el navegador de la consola y poner Linux a mano, y a veces el jailbreak no sale a la primera. Puede estar encendida todo el día. Lo que no hace es volver sola.
- **No tiene reposo.** Linux en la PS4 no sabe suspenderse. O está encendida o está apagada.
- **Es lenta.** Ocho núcleos de 2013 a 1,6 GHz, sin AVX2, y 8 GB de memoria a medias con la gráfica. En la mía, con disco duro y no SSD, Chrome tarda como medio minuto en abrirse la primera vez. No es máquina para compilar cosas grandes.
- **La uso yo y nadie más.** Una consola, con Linux en su propio disco desde el 29 de diciembre de 2026. No puedo presumir de meses encendida.
- **El panel va por http, sin cifrar.** Es para la red de casa. Nunca abras un puerto del router hacia él.

## Lo que cuesta y lo que gasta

Barata de comprar, o gratis si la tienes en un cajón. De mantener encendida, no tanto.

| | Precio | Dónde y cuándo |
|---|---|---|
| PS4 de 500 GB, segunda mano | 108,95 € | [Cash Converters](https://www.cashconverters.es/es/es/comprar/videojuegos-y-consolas/ps4/consolas/), 29 de diciembre de 2026 |
| PS4 Slim de 500 GB, segunda mano | 126,95 € | La misma página, el mismo día |
| Raspberry Pi 5 de 8 GB, nueva, solo la placa | 175 dólares | [PCWorld](https://pcworld.com/article/3275871/ouch-the-raspberry-pi-5-just-hit-an-eye-watering-385.html), 3 de noviembre de 2026. No he podido confirmar un precio en España |

La Raspberry tiene lo suyo a favor: no necesita jailbreak, arranca sola cuando vuelve la luz y, casi seguro, gasta mucha menos electricidad; no las he comparado.

[Sony midió](https://www.playstation.com/en-gb/legal/ecodesign/) entre 40 y 84 W en el menú de inicio de la PlayStation, según el modelo. Si con Linux gastara lo mismo, serían de 29 a 60 kWh al mes: multiplícalo por lo que pagues en tu factura. La cuenta es mía y el «si», también: **no he medido mi consola, ni he encontrado a nadie que haya medido una PS4 con Linux.** Podría ser más, porque [este kernel](https://gitlab.com/rmuxnet/linux) deja la gráfica a tope aunque no haga nada. La tabla por modelos está en [compatibilidad](docs/compatibility.md#power).

## Para saber más

Estos documentos están en inglés:

- [Cómo funciona](docs/how-it-works.md)
- [En qué se ha probado](docs/compatibility.md)
- [Linux en el disco de la consola](docs/internal-disk.md): cómo está hecho en la mía, qué puede salir mal y por qué ese código no está aquí
- [Seguridad](SECURITY.md)

## Gracias

Esto se apoya en el trabajo de otros: [t3os](https://github.com/pingdotgg/t3os) y [T3 Code](https://github.com/pingdotgg/t3code), de T3 Tools; la [guía](https://github.com/DionKill/ps4-linux-tutorial) de DionKill; el [kernel](https://gitlab.com/rmuxnet/linux) de rmuxnet y [de quienes vinieron antes](https://dionkill.github.io/ps4-linux-tutorial/ending); [Thebe](https://gitlab.com/gaycorp/thebe-initramfs), [WebKitty](https://github.com/ArabPixel/WebKitty) y [GoldHEN](https://github.com/GoldHEN/GoldHEN). Qué está copiado aquí, qué está solo enlazado y con qué licencia: [THIRD_PARTY.md](THIRD_PARTY.md).

El vídeo no está en este repositorio. Su música es [«Funky Fusion (Instrumental)»](https://ccmixter.org/files/tobias_weber/58119), de Aussens@iter (Tobias Weber), [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/), cortada y ajustada a la imagen. Su voz es sintética.

El código propio de este proyecto tiene [licencia MIT](LICENSE). Está escrito con Claude Code.
