# Build all OH Pilot images from this repository using pinned official base images.
# Usage:
#   $env:REGISTRY_MIRROR="docker.m.daocloud.io"; .\deploy\build-images.ps1 [-Tag audit]
param(
  [string]$Tag = $(if ($env:OHP_IMAGE_TAG) { $env:OHP_IMAGE_TAG } else { 'local' }),
  [string]$RegistryMirror = $(if ($env:REGISTRY_MIRROR) { $env:REGISTRY_MIRROR } else { 'docker.m.daocloud.io' }),
  [string]$NpmRegistry = $(if ($env:NPM_REGISTRY) { $env:NPM_REGISTRY } else { 'https://registry.npmmirror.com' }),
  [string]$AptMirror = $(if ($env:APT_MIRROR) { $env:APT_MIRROR } else { 'repo.huaweicloud.com' }),
  [string]$Namespace = $(if ($env:DOCKERHUB_NAMESPACE) { $env:DOCKERHUB_NAMESPACE } else { 'baofengzhongdeni' })
)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)

Write-Host "==> Building images with TAG=$Tag, REGISTRY_MIRROR=$RegistryMirror"
docker build --build-arg "REGISTRY_MIRROR=$RegistryMirror" -f Dockerfile.backend  -t "$Namespace/one-host-pilot-api:$Tag" .
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
docker build --build-arg "REGISTRY_MIRROR=$RegistryMirror" -f Dockerfile.frontend -t "$Namespace/one-host-pilot-web:$Tag" .
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
docker build --build-arg "REGISTRY_MIRROR=$RegistryMirror" --build-arg "NPM_REGISTRY=$NpmRegistry" --build-arg "APT_MIRROR=$AptMirror" -f Dockerfile.claude -t "$Namespace/one-host-pilot-claude:$Tag" .
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Write-Host "==> Built $Namespace/one-host-pilot-{api,web,claude}:$Tag"
