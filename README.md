![liebe](assets/banner.png)

> **deprecated.** [femme](https://github.com/fmtracker/femme#cover-art) now finds cover art itself. its readme says which variables to move.

small go api for album and artist cover art. it tries multiple sources and returns the image bytes.

## run

```sh
nix develop
go run ./cmd/liebe
```

server listens on `:8080` (set `LIEBE_ADDR` to change it).

## docker

```sh
docker build -t liebe .
docker run -d --restart unless-stopped --env-file .env -p 127.0.0.1:8080:8080 liebe
```

`.env` holds the variables under config as `NAME=value`, without quotes.

## endpoints

- `GET /art/album?artist=...&album=...&size=small|medium|large&provider=...`
- `GET /art/artist?artist=...&size=...&provider=...`
- `GET /art/album/{provider}?artist=...&album=...&size=...`
- `GET /art/artist/{provider}?artist=...&size=...`
- `GET /art/providers`
- `GET /openapi.yaml`
- `GET /healthz`

`provider` can be `applemusic`, `spotify`, `deezer`, or `all` (default).

`all` tries sources in priority order and returns the first hit: **apple music > deezer > spotify**. sources without credentials are skipped. when deezer only has something with another name, spotify is asked first.

## config

spotify needs credentials:

```sh
SPOTIFY_CLIENT_ID=...
SPOTIFY_CLIENT_SECRET=...
```

apple music needs a token:

```sh
APPLE_MUSIC_TOKEN=...
```

a file that keeps what spotify answered across restarts (the docker image uses `/data/state.json`, so mount a volume on `/data`):

```sh
LIEBE_STATE=/var/lib/liebe/state.json
```

cors (comma-separated origins, or `*`):

```sh
LIEBE_CORS_ORIGINS=https://example.com,https://app.example.com
```

## notes

- responses are cached in memory for 24 hours, at most 64 MiB of images.
- when all sources miss, the api returns `404` and remembers it for an hour.
- spotify gets at most 200 searches in 24 hours, and one every 10 seconds after a burst of 10. one search serves all sizes and is remembered for 30 days, or 7 when it found nothing. the log says how many each hour had. a cover that had to wait is tried again after 5 minutes.
- a source that answers `429` gets no requests for as long as it asks. the other sources go on.
- when a selected provider is unavailable or upstream calls fail, the api returns `502`. when a source that may have the art limits requests, it returns `503`.
