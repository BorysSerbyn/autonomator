# autono-relay in a container: the static binary, run as a user of its own.
# Build it from a folder holding this file and the binary:
#   cp "$(command -v autono-relay)" . && docker build -t autono-relay .
# (podman build works the same.) compose.yaml runs it.
FROM alpine:3.23
# ssh reaches the cores; the binary carries its own time zones. Its config
# is /etc/autono-relay, its state /var/lib/autono-relay (the XDG folders).
RUN apk add --no-cache openssh-client \
 && adduser -D -H -u 10001 relay \
 && mkdir -p /etc/autono-relay /var/lib/autono-relay \
 && chown relay /var/lib/autono-relay
COPY --chmod=755 autono-relay /usr/local/bin/autono-relay
USER relay
ENV XDG_CONFIG_HOME=/etc XDG_STATE_HOME=/var/lib TZ=UTC
EXPOSE 8470
ENTRYPOINT ["autono-relay"]
CMD ["serve"]
