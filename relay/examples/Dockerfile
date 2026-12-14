FROM alpine:3.23
RUN apk add --no-cache openssh-client ca-certificates \
 && adduser -D -H -u 10001 relay \
 && mkdir -p /etc/autono-relay /var/lib/autono-relay \
 && chown relay /var/lib/autono-relay
COPY --chmod=755 autono-relay /usr/local/bin/autono-relay
USER relay
ENV XDG_CONFIG_HOME=/etc XDG_STATE_HOME=/var/lib TZ=UTC
EXPOSE 8470
ENTRYPOINT ["autono-relay"]
CMD ["serve"]
