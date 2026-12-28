FROM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /liebe ./cmd/liebe && mkdir /data

FROM scratch
# For HTTPS to the cover sources.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /liebe /liebe
# A new volume takes the owner of the directory it is mounted on.
COPY --from=build --chown=65534:65534 /data /data
ENV LIEBE_STATE=/data/state.json
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/liebe"]
