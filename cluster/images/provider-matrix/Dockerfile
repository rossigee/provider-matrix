FROM gcr.io/distroless/static@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a

# OpenContainers Image Spec Labels
LABEL org.opencontainers.image.title="provider-matrix"
LABEL org.opencontainers.image.description="Crossplane provider for Matrix homeserver management"
LABEL org.opencontainers.image.vendor="rossigee"
LABEL org.opencontainers.image.licenses="Apache-2.0"
LABEL org.opencontainers.image.source="https://github.com/rossigee/provider-matrix"
LABEL org.opencontainers.image.url="https://github.com/rossigee/provider-matrix"
LABEL org.opencontainers.image.documentation="https://github.com/rossigee/provider-matrix/blob/master/README.md"

ARG TARGETOS
ARG TARGETARCH

COPY bin/$TARGETOS\_$TARGETARCH/provider /usr/local/bin/provider

USER 65532
ENTRYPOINT ["/usr/local/bin/provider"]