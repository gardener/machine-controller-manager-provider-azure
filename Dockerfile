# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

#############      builder                          #############
FROM --platform=$BUILDPLATFORM golang:1.26.10 AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /go/src/github.com/gardener/machine-controller-manager-provider-azure
COPY . .

RUN GOOS=$TARGETOS GOARCH=$TARGETARCH .ci/build

#############      machine-controller               #############
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS machine-controller
WORKDIR /

COPY --from=builder /go/src/github.com/gardener/machine-controller-manager-provider-azure/bin/rel/machine-controller /machine-controller
ENTRYPOINT ["/machine-controller"]
