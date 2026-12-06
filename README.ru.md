[English](README.md) · **Русский**

# WHIPtoRTSP

Публикуйте из OBS (или любого WHIP-клиента) по WebRTC, забирайте поток по
RTSP через ffmpeg, VLC или видеорегистратор. Один небольшой бинарный файл
на Go, без ffmpeg, без GStreamer и без перекодирования: H.264 и
Opus/G.711 уходят такими, какими пришли.

```
OBS ── WHIP (WebRTC) ──► WHIPtoRTSP ── RTSP ──► ffmpeg, VLC, NVR
     http://host:8083/whip/live      rtsp://host:5541/live
```

- **WHIP на вход.** `POST /whip/<имя>` с SDP offer, в ответ `201` с
  answer, `DELETE` останавливает. Bearer-токен по желанию.
- **RTSP на выход.** `rtsp://host:5541/<имя>`, RTP поверх TCP. Новый
  зритель начинает с последнего ключевого кадра, картинка появляется
  сразу.
- Видео **H.264**, звук **Opus, PCMA или PCMU**, без изменений.
- **Страница статуса** на `http://host:8083/` показывает живые потоки.
- Сделано на [vdk](https://github.com/deepch/vdk) `format/whip`.

Настройка OBS, ffmpeg, Docker и NAT: [doc/guide.md](doc/guide.md).

## Быстрый старт

Нужен Go 1.25 или новее.

```bash
git clone https://github.com/deepch/WHIPtoRTSP
cd WHIPtoRTSP
go run .
```

1. OBS 30 или новее → **Настройки → Трансляция** → Сервис **WHIP**,
   Сервер `http://127.0.0.1:8083/whip/live`. Начните трансляцию.
2. Смотрите:

```bash
ffplay -rtsp_transport tcp rtsp://127.0.0.1:5541/live
```

Сборка бинарного файла (страница статуса встроена в него):

```bash
CGO_ENABLED=0 go build -o whiptortsp .
./whiptortsp -config /etc/whiptortsp.json
```

Docker:

```bash
docker build -t whiptortsp .
docker run --network host -v $PWD/config.json:/app/config.json whiptortsp
```

## config.json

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

| Ключ | По умолчанию | Значение |
|---|---|---|
| `http_port` | `:8083` | WHIP (`/whip/<имя>`) и страница статуса |
| `rtsp_port` | `:5541` | RTSP (`rtsp://host:port/<имя>`) |
| `token` | пусто | публикующий должен прислать `Authorization: Bearer <token>` (в OBS поле Bearer Token) |
| `rtsp_user`, `rtsp_password` | пусто | Basic-авторизация для RTSP-зрителей |
| `ice_servers` | пусто | дополнительные STUN/TURN; `stun:stun.l.google.com:19302` используется всегда, если не задан `no_default_stun` |
| `ice_username`, `ice_credential` | пусто | логин и пароль TURN |
| `no_default_stun` | `false` | не использовать STUN Google (только локальная сеть) |
| `ice_candidates` | пусто | публичные IP для объявления (1:1 NAT, bridge-сеть Docker, облачная ВМ) |
| `webrtc_port` | `0` | все публикации на одном UDP-порту |
| `webrtc_port_min`, `webrtc_port_max` | `0` | диапазон UDP-портов для WebRTC |

## Ограничения

- Видео только H.264. B-кадры в кодировщике должны быть выключены:
  WebRTC их не передаёт.
- RTSP отдаётся поверх TCP. Клиент, который просит UDP, получает
  `461 Unsupported Transport` и повторяет запрос по TCP, как это делает
  ffmpeg. Для VLC добавьте `--rtsp-tcp`, если он не переключится сам.
- Без trickle ICE: все кандидаты сразу в answer.

## Лицензия

MIT
