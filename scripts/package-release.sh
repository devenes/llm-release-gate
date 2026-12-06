#!/usr/bin/env bash
set -euo pipefail

VERSION="${VERSION:-0.2.0}"
BUILD_TYPE="${BUILD_TYPE:-release}"
DIST_DIR="${DIST_DIR:-dist}"

sha256_hash() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$@"
  else
    sha256sum "$@"
  fi
}

sha256_check() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 -c "$@"
  else
    sha256sum -c "$@"
  fi
}

GIT_COMMIT="$(git rev-parse HEAD)"
BUILD_DATE="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"
GO_VERSION="$(go env GOVERSION)"
HOST_OS="$(go env GOHOSTOS)"
HOST_ARCH="$(go env GOHOSTARCH)"

PKG_IMPORT="github.com/devenes/llm-release-gate/internal/result"
LDFLAGS="-s -w -X ${PKG_IMPORT}.ToolVersion=${VERSION} -X ${PKG_IMPORT}.GitCommit=${GIT_COMMIT} -X ${PKG_IMPORT}.BuildDate=${BUILD_DATE} -X ${PKG_IMPORT}.BuildType=${BUILD_TYPE}"

rm -rf "${DIST_DIR}"
mkdir -p "${DIST_DIR}"

TARGETS=(
  "darwin/arm64"
  "darwin/amd64"
  "linux/amd64"
  "linux/arm64"
  "windows/amd64"
)

MANIFEST_ENTRIES=""

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"

  EXT=""
  ARCHIVE_EXT="tar.gz"
  if [ "${GOOS}" = "windows" ]; then
    EXT=".exe"
    ARCHIVE_EXT="zip"
  fi

  BIN_NAME="llm-release-gate_${VERSION}_${GOOS}_${GOARCH}${EXT}"
  BIN_PATH="${DIST_DIR}/${BIN_NAME}"
  STAGE_DIR="${DIST_DIR}/stage_${GOOS}_${GOARCH}"
  ARCHIVE_NAME="llm-release-gate_${VERSION}_${GOOS}_${GOARCH}.${ARCHIVE_EXT}"
  ARCHIVE_PATH="${DIST_DIR}/${ARCHIVE_NAME}"

  echo "==> Building ${GOOS}/${GOARCH} -> ${BIN_PATH}"
  CGO_ENABLED=0 GOOS="${GOOS}" GOARCH="${GOARCH}" \
    go build -trimpath -ldflags="${LDFLAGS}" -o "${BIN_PATH}" ./cmd/llm-release-gate

  RUNTIME_TESTED="false"
  if [ "${GOOS}" = "${HOST_OS}" ] && [ "${GOARCH}" = "${HOST_ARCH}" ]; then
    echo "==> Running host runtime verification on ${BIN_PATH}"
    "${BIN_PATH}" version >/dev/null
    "${BIN_PATH}" validate --suite examples/basic/suite.yaml --candidate examples/basic/candidate.yaml >/dev/null
    RUNTIME_TESTED="true"
  fi

  mkdir -p "${STAGE_DIR}"
  cp "${BIN_PATH}" "${STAGE_DIR}/llm-release-gate${EXT}"
  cp README.md CHANGELOG.md "${STAGE_DIR}/"
  if [ -f LICENSE ]; then
    cp LICENSE "${STAGE_DIR}/"
  fi

  if [ "${ARCHIVE_EXT}" = "zip" ]; then
    (cd "${STAGE_DIR}" && zip -q -r "../${ARCHIVE_NAME}" .)
  else
    tar -C "${STAGE_DIR}" -czf "${ARCHIVE_PATH}" .
  fi
  rm -rf "${STAGE_DIR}"

  BIN_SHA256="$(sha256_hash "${BIN_PATH}" | awk '{print $1}')"
  BIN_SIZE="$(wc -c < "${BIN_PATH}" | tr -d ' ')"
  ARC_SHA256="$(sha256_hash "${ARCHIVE_PATH}" | awk '{print $1}')"
  ARC_SIZE="$(wc -c < "${ARCHIVE_PATH}" | tr -d ' ')"

  ENTRY=$(cat <<EOF
    {
      "os": "${GOOS}",
      "arch": "${GOARCH}",
      "binary": "${BIN_NAME}",
      "binarySizeBytes": ${BIN_SIZE},
      "binarySha256": "sha256:${BIN_SHA256}",
      "archive": "${ARCHIVE_NAME}",
      "archiveSizeBytes": ${ARC_SIZE},
      "archiveSha256": "sha256:${ARC_SHA256}",
      "compiled": true,
      "runtimeTested": ${RUNTIME_TESTED}
    }
EOF
)
  if [ -n "${MANIFEST_ENTRIES}" ]; then
    MANIFEST_ENTRIES="${MANIFEST_ENTRIES},"$'\n'"${ENTRY}"
  else
    MANIFEST_ENTRIES="${ENTRY}"
  fi
done

cat > "${DIST_DIR}/manifest.json" <<EOF
{
  "schemaVersion": "llm-release-gate.manifest/v1",
  "application": "llm-release-gate",
  "version": "${VERSION}",
  "buildType": "${BUILD_TYPE}",
  "gitCommit": "${GIT_COMMIT}",
  "buildDate": "${BUILD_DATE}",
  "goVersion": "${GO_VERSION}",
  "hostPlatform": "${HOST_OS}/${HOST_ARCH}",
  "cgoEnabled": false,
  "artifacts": [
${MANIFEST_ENTRIES}
  ]
}
EOF

(
  cd "${DIST_DIR}"
  sha256_hash llm-release-gate_* manifest.json > SHA256SUMS
  sha256_check SHA256SUMS
)

echo "==> Release packaging complete in ${DIST_DIR}/"
