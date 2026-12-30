[English](README.md) · [Русский](README.ru.md) · [简体中文](README.zh-CN.md) · **Español** · [Português (Brasil)](README.pt-BR.md) · [Deutsch](README.de.md) · [Français](README.fr.md)

# WHIPtoRTSP

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Guía](doc/guide.md) · [API](doc/api.md) · [Configuración](config.json) · [Compose](doc/compose.yaml) · [Compilación local](go.mod)

**Flujo multimedia** · WHIP → RTSP · H.264 · Opus / G.711

Publica desde el navegador u OBS. Abre la dirección RTSP en VLC o un grabador.

<p align="center">
  <img src="doc/img/desktop-stream.jpg" alt="Stream page in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-stream.jpg" alt="Stream page on a phone" width="22%">
</p>

## Inicio local · Go 1.26.0+

Usa una fuente de prueba propia. Guarda las credenciales fuera del repositorio. Ejecuta un solo servidor a la vez. Envía H.264 desde el navegador o desde OBS.

```sh
git clone https://github.com/deepch/WHIPtoRTSP.git
cd WHIPtoRTSP
go run . -config config.json
```

### Configuración · [config.json](config.json)

```json
{
  "server": {
    "http_port": ":8083",
    "rtsp_port": ":5541",
    "token": "",
    "ice_servers": [],
    "ice_candidates": [],
    "webrtc_port": 0
  }
}
```

Abre la página indicada. Si no hay imagen, comprueba el primer fotograma clave, el códec y el cortafuegos.

<http://127.0.0.1:8083/publish/demo> · [API](doc/api.md) `POST /whip/demo`

Usa H.264 con fotogramas clave frecuentes. Con WebRTC comprueba ICE aunque HTTP funcione.

`ffplay -rtsp_transport tcp rtsp://127.0.0.1:5541/demo`

### Docker Compose · Linux

Construye la imagen localmente. El ejemplo de Compose usa la red del anfitrión en Linux. Usa una red privada.

```sh
docker compose -f doc/compose.yaml up --build
```

La dirección de bucle local dentro del contenedor apunta al propio contenedor. Para una fuente del anfitrión, indica una dirección accesible en una copia privada de la configuración.

En la red bridge, añade estos campos a server e indica una dirección accesible del anfitrión en ice_candidates. `webrtc_port=8443`.

```sh
docker build -t whiptortsp:local .
docker run --rm -p 8083:8083 -p 8443:8443/udp -p 8443:8443/tcp -p 5541:5541 -v "$PWD/config.json:/app/config.json:ro" whiptortsp:local
```

### Desarrollo

```sh
go test -short ./...
python3 .github/check_docs.py
```

Proyectos relacionados · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
