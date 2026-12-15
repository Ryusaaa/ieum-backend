$ErrorActionPreference = "Stop"

$unformatted = gofmt -l .
if ($unformatted) {
    Write-Error "Unformatted Go files:`n$unformatted"
}

go vet ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

if (Get-Command golangci-lint -ErrorAction SilentlyContinue) {
    golangci-lint run
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

if (Get-Command gcc -ErrorAction SilentlyContinue) {
    $env:CGO_ENABLED = "1"
    go test -race ./...
} else {
    go test ./...
}
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
