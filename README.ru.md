[English](README.md) · **Русский**

# WHIPtoRTSP

Публикуйте из OBS, браузера или любого WHIP-клиента по WebRTC и забирайте
поток по RTSP через ffmpeg, VLC или видеорегистратор. Один небольшой
бинарный файл на Go, без ffmpeg, без GStreamer и без перекодирования:
H.264 и Opus/G.711 уходят такими, какими пришли.

> Обратное направление, RTSP-камеры в браузере, это
> [RTSPtoWebRTC](https://github.com/deepch/RTSPtoWebRTC).

<p align="center">
  <img src="doc/img/desktop-stream.jpg" alt="Страница потока в браузере" width="74%">
  &nbsp;
  <img src="doc/img/mobile-stream.jpg" alt="Страница потока на телефоне" width="22%">
</p>

- **WHIP на вход.** `POST /whip/<имя>` с SDP offer, в ответ `201` с
  answer, `DELETE` останавливает (RFC 9725). OBS 30+, браузеры,
  gstreamer `whipclientsink`, ffmpeg 8. Bearer-токен по желанию.
- **RTSP на выход.** `rtsp://host:5541/<имя>`. Новый зритель начинает с
  последнего ключевого кадра, картинка появляется сразу.
- **Эфир прямо из браузера.** Веб-интерфейс публикует камеру и микрофон
  по WHIP, OBS не нужен.
- Видео **H.264**, звук **Opus, PCMA или PCMU**, без изменений. Ключевые
  кадры запрашиваются каждые 2 с, смена разрешения отслеживается.
- **Маленький.** Один статический бинарник со встроенным интерфейсом, без
  cgo и ffmpeg.

| Руководство | Архитектура | API |
|---|---|---|
| [установка, OBS, сеть, решение проблем](doc/guide.md) | [схемы потока данных, жизненного цикла и таймаутов](doc/architecture.md) | [WHIP и статус с примерами](doc/api.md) |

## Быстрый старт

Нужен Go 1.25 или новее.

```bash
git clone https://github.com/deepch/WHIPtoRTSP
cd WHIPtoRTSP
go run .
```

1. OBS → **Настройки → Трансляция** → Сервис **WHIP**, Сервер
   `http://127.0.0.1:8083/whip/live`. Начните трансляцию.
   Или откройте <http://127.0.0.1:8083/publish/live> и нажмите **Go live**.
2. Смотрите:

```bash
ffplay -rtsp_transport tcp rtsp://127.0.0.1:5541/live
```

Веб-интерфейс встроен в бинарный файл, поэтому собранный бинарник
запускается из любого каталога:

```bash
CGO_ENABLED=0 go build -o whiptortsp .
./whiptortsp -config /etc/whiptortsp.json
```

Docker:

```bash
docker build -t whiptortsp .
docker run --network host -v $PWD/config.json:/app/config.json whiptortsp
```

WebRTC-медиа идёт по UDP-портам, которые выбираются при работе, поэтому в
Docker используйте `--network host`, либо посадите всех публикующих на
один порт через `webrtc_port`, пробросьте его
(`-p 8189:8189/udp -p 8083:8083 -p 5541:5541`) и укажите IP хоста в
`ice_candidates`.

<p align="center">
  <img src="doc/img/desktop-publish.jpg" alt="Публикация камеры из браузера" width="74%">
  &nbsp;
  <img src="doc/img/mobile-publish.jpg" alt="Страница публикации на телефоне" width="22%">
</p>

## Как это работает

```mermaid
flowchart LR
    obs["OBS"] -- "WHIP<br/>(WebRTC)" --> whip["vdk format/whip<br/>Session на каждого публикующего"]
    br["браузер"] -- "WHIP" --> whip
    whip --> hub[("hub<br/>GOP-кэш на поток")]
    hub --> r1["RTSP-зритель"] -- "RTP по TCP" --> v1["ffmpeg"]
    hub --> r2["RTSP-зритель"] -- "RTP по TCP" --> v2["VLC, NVR"]
```

1. Публикующий отправляет SDP offer на `/whip/<имя>`. Сервер отвечает
   SDP со всеми ICE-кандидатами (без trickle ICE) и `Location` сессии.
2. Поднимаются ICE и DTLS, приходит RTP. Сессия переупорядочивает пакеты
   (с перезапросом потерь через NACK), собирает целые кадры и ждёт SPS и
   PPS; после этого поток появляется под своим именем.
3. Каждый RTSP-зритель читает из очереди потока, начиная с последнего
   ключевого кадра, и получает RTP внутри своего RTSP-соединения. Ничего
   не декодируется.
4. `DELETE` на `Location` или обрыв соединения удаляет поток и отключает
   зрителей. Новый публикующий с тем же именем заменяет старого.

Схемы последовательности, жизненного цикла и сети:
[doc/architecture.md](doc/architecture.md).

Код разбит на несколько небольших пакетов:

| Пакет | Задача |
|---|---|
| vdk `format/whip` | WHIP-эндпоинт, WebRTC-сессия, RTP → `av.Packet` |
| `internal/hub` | потоки по имени, у каждого `pubsub.Queue` |
| `internal/rtspserver` | RTSP-сервер: DESCRIBE, SETUP, PLAY, RTP по TCP |
| `internal/server` | веб-страницы, JSON API, подключение WHIP |
| `internal/config` | `config.json`: разбор, значения по умолчанию, проверка |

`main.go` связывает их и обрабатывает флаги и остановку.

## Настройка

```json
{
  "server": {
    "http_port": ":8083",
    "rtsp_port": ":5541",
    "token": "",
    "rtsp_user": "",
    "rtsp_password": "",
    "ice_servers": [],
    "ice_username": "",
    "ice_credential": "",
    "ice_candidates": [],
    "webrtc_port": 0,
    "webrtc_port_min": 0,
    "webrtc_port_max": 0
  }
}
```

| Ключ | Значение |
|---|---|
| `http_port` | WHIP (`/whip/<имя>`) и веб-интерфейс, `:8083` или `127.0.0.1:8083` |
| `rtsp_port` | RTSP (`rtsp://host:port/<имя>`), по умолчанию `:5541` |
| `token` | публикующий должен прислать `Authorization: Bearer <token>` (в OBS поле Bearer Token; страница публикации спросит его) |
| `rtsp_user`, `rtsp_password` | Basic-авторизация для RTSP-зрителей, оба или ни одного |
| `ice_servers` | дополнительные STUN/TURN. `stun:stun.l.google.com:19302` используется всегда, если не задан `no_default_stun`. Они же передаются браузеру |
| `ice_username`, `ice_credential` | логин и пароль TURN |
| `no_default_stun` | не использовать STUN Google (только локальная сеть) |
| `ice_candidates` | публичные IP для объявления (bridge-сеть Docker, облачная ВМ, 1:1 NAT) |
| `webrtc_port` | один UDP-порт для всех публикующих; его и пробрасывать на роутере или из Docker |
| `webrtc_port_min`, `webrtc_port_max` | диапазон UDP-портов для медиа, оба или ни одного |

Неизвестные ключи выводятся при запуске. Без файла конфигурации сервер
стартует с флагами: `-listen :8083 -rtsp :5541 -token secret`.
`-config path` задаёт файл.

## HTTP API

| Запрос | Ответ |
|---|---|
| `POST /whip/{name}`, `Content-Type: application/sdp` | `201`, SDP answer, `Location: /whip/{name}/{id}` |
| `DELETE /whip/{name}/{id}` | `200`, поток завершается |
| `GET /api/streams` | живые потоки: кодеки, публикующий, зрители, байты |
| `GET /api/stream/{name}` | один поток, `404` если он не в эфире |
| `GET /` | страница первого живого потока или инструкция |
| `GET /stream/{name}` | страница потока с RTSP-ссылкой и командами |
| `GET /publish/{name}` | публикация камеры из браузера |

Подробности, коды ошибок и примеры curl: [doc/api.md](doc/api.md).

## Ограничения

- **Кодеки.** Видео только H.264 (offer с одними VP8, VP9, AV1
  отклоняется с 400; OBS и браузеры отправляют H.264, когда выбора нет).
  Звук: Opus, PCMA, PCMU. B-кадры должны быть выключены: WebRTC их не
  передаёт.
- **RTSP-транспорт.** RTP идёт внутри TCP-соединения RTSP. Клиент,
  который просит UDP, получает `461 Unsupported Transport` и повторяет по
  TCP, как ffmpeg; для VLC добавьте `--rtsp-tcp`, если он не переключится.
- **Сеть.** WebRTC нужен UDP-путь от публикующего к серверу. Через
  интернет, за NAT или в Docker пробросьте `webrtc_port` и укажите
  публичный IP в `ice_candidates`, либо используйте TURN.
- **Без trickle ICE.** Все кандидаты в answer; на `PATCH` ответ 405.
- **Публикация из браузера** работает только по `https://` или на
  `localhost` (доступ к камере есть только у защищённых страниц).

## Разработка

```bash
go test -race ./...
```

Сквозной тест запускает настоящего WebRTC-публикующего на pion и читает
поток обратно RTSP-клиентом vdk. После изменения классов в `web/`
пересоберите CSS автономным
[Tailwind CLI](https://github.com/tailwindlabs/tailwindcss/releases/tag/v4.1.17):
`tailwindcss -i tools/tailwind/input.css -o web/static/css/app.css --minify`.

## Лицензия

MIT. Автор: [deepch](https://github.com/deepch).
