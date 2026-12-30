[English](README.md) · [Русский](README.ru.md) · [简体中文](README.zh-CN.md) · [Español](README.es.md) · **Português (Brasil)** · [Deutsch](README.de.md) · [Français](README.fr.md)

# WHIPtoRTSP

[![Go 1.26.0](https://img.shields.io/badge/Go-1.26.0-007d9c)](go.mod) [![MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Guia](doc/guide.md) · [API](doc/api.md) · [Configuração](config.json) · [Compose](doc/compose.yaml) · [Compilação local](go.mod)

**Fluxo de mídia** · WHIP → RTSP · H.264 · Opus / G.711

Publique pelo navegador ou OBS. Abra o endereço RTSP no VLC ou gravador.

<p align="center">
  <img src="doc/img/desktop-stream.jpg" alt="Stream page in a desktop browser" width="74%">
  &nbsp;
  <img src="doc/img/mobile-stream.jpg" alt="Stream page on a phone" width="22%">
</p>

## Início local · Go 1.26.0+

Use uma fonte de teste própria. Guarde as credenciais fora do repositório. Execute um servidor por vez. Envie H.264 pelo navegador ou OBS.

```sh
git clone https://github.com/deepch/WHIPtoRTSP.git
cd WHIPtoRTSP
go run . -config config.json
```

### Configuração · [config.json](config.json)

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

Abra a página abaixo. Se não houver imagem, confira o primeiro quadro-chave, o codec e o firewall.

<http://127.0.0.1:8083/publish/demo> · [API](doc/api.md) `POST /whip/demo`

Use H.264 com quadros-chave frequentes. Com WebRTC, verifique o ICE mesmo quando o HTTP funcionar.

`ffplay -rtsp_transport tcp rtsp://127.0.0.1:5541/demo`

### Docker Compose · Linux

Crie a imagem localmente. O exemplo do Compose usa a rede do host no Linux. Use uma rede privada.

```sh
docker compose -f doc/compose.yaml up --build
```

Dentro do contêiner, o endereço de loopback aponta para o próprio contêiner. Para uma fonte no host, use um endereço acessível em uma cópia privada da configuração.

Na rede bridge, defina estes campos em server e informe um endereço acessível do host em ice_candidates. `webrtc_port=8443`.

```sh
docker build -t whiptortsp:local .
docker run --rm -p 8083:8083 -p 8443:8443/udp -p 8443:8443/tcp -p 5541:5541 -v "$PWD/config.json:/app/config.json:ro" whiptortsp:local
```

### Desenvolvimento

```sh
go test -short ./...
python3 .github/check_docs.py
```

Projetos relacionados · [RTSPtoWeb](https://github.com/deepch/RTSPtoWeb) · [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC) · [vdk](https://github.com/deepch/vdk) · [MIT](LICENSE)
