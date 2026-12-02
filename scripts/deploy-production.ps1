<#
.SYNOPSIS
  Rilis production ERP Azhan: API (api.azhan.id), dashboard (office.azhan.id), web Hana (hanatours.co.id),
  dan web Alsha (alsha.travel).

.DESCRIPTION
  Membangun dari origin/main di laptop, mengirim SATU berkas ke server, lalu menjalankan skrip di
  scripts/production/ lewat satu sesi SSH. Server memblokir IP yang membuka banyak koneksi SSH beruntun
  (Fail2Ban), jadi skrip ini sengaja hemat koneksi.

  Panduan lengkap dan langkah pertama kali: docs/deploy-production.md.

.EXAMPLE
  $env:ERP_PROD_SSH = "deploy@<ip-server>"
  .\scripts\deploy-production.ps1 -Bagian api,office

.EXAMPLE
  .\scripts\deploy-production.ps1 -Bagian hana,alsha
#>
param(
  [Parameter(Mandatory = $true)]
  [ValidateSet('api', 'office', 'hana', 'alsha')]
  [string[]]$Bagian,

  # user@host server production. Tidak ditulis di repo (repo publik).
  [string]$Server = $env:ERP_PROD_SSH,

  [string]$Kunci = (Join-Path $HOME '.ssh\aapanel_deploy'),

  [string]$Ref = 'origin/main',

  [string]$RepoWeb = (Join-Path (Split-Path (Split-Path $PSScriptRoot -Parent) -Parent) 'azhan-booking'),

  [string]$ApiUrl = 'https://api.azhan.id',

  # Bangun paket saja, simpan di folder ini, tanpa menghubungi server.
  [string]$HanyaBangun
)

$ErrorActionPreference = 'Stop'
if (-not $HanyaBangun) {
  if (-not $Server) { throw 'Isi -Server atau $env:ERP_PROD_SSH (contoh: deploy@<ip-server>).' }
  if (-not (Test-Path $Kunci)) { throw "Kunci SSH tidak ditemukan: $Kunci" }
}

$proyekWeb = @{ hana = 'hanatours'; alsha = 'alsha' }
$web = @('hana', 'alsha') | Where-Object { $Bagian -contains $_ }
$repo = Split-Path $PSScriptRoot -Parent
$ssh = @('-i', $Kunci, '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=20', '-o', 'ServerAliveInterval=15')
$kerja = Join-Path ([IO.Path]::GetTempPath()) ("rilis-erp-" + [Guid]::NewGuid().ToString('N').Substring(0, 8))
$paket = Join-Path $kerja 'paket'
$wt = Join-Path $kerja 'erp'
New-Item -ItemType Directory -Force $paket | Out-Null

function Invoke-Cek([string]$Langkah, [scriptblock]$Blok) {
  Write-Host "== $Langkah"
  # PowerShell 5.1 menganggap keluaran stderr program (peringatan npm/vite/git) sebagai galat fatal bila
  # ErrorActionPreference = Stop. Di sini hasil dinilai dari exit code saja.
  $lama = $ErrorActionPreference
  $ErrorActionPreference = 'Continue'
  try { & $Blok 2>&1 | ForEach-Object { Write-Host "   $_" } }
  finally { $ErrorActionPreference = $lama }
  if ($LASTEXITCODE -ne 0) { throw "$Langkah gagal (exit $LASTEXITCODE)" }
}

# Koneksi ke server kadang ditolak sesaat (exit 255), biasanya di unggahan pertama rilis (tiga kali pada 2026-12-02;
# percobaan berikutnya selalu lolos). Hanya untuk langkah yang aman diulang (scp); exit selain 255 langsung gagal.
# Jangan dipakai untuk ssh yang menjalankan skrip rilis: koneksi yang putus di tengah jalan juga exit 255.
function Invoke-Ulang([string]$Langkah, [scriptblock]$Blok, [int]$Maks = 3) {
  for ($i = 1; $i -le $Maks; $i++) {
    try { Invoke-Cek $Langkah $Blok; return }
    catch {
      if ($LASTEXITCODE -ne 255 -or $i -eq $Maks) { throw }
      $jeda = 20 * $i
      Write-Host "   koneksi ditolak (exit 255), dicoba lagi dalam $jeda detik (percobaan $($i + 1) dari $Maks)"
      Start-Sleep -Seconds $jeda
    }
  }
}

try {
  $butuhErp = ($Bagian -contains 'api') -or ($Bagian -contains 'office')
  if ($butuhErp) {
    Invoke-Cek "Ambil $Ref erp-azhan" { git -C $repo fetch --quiet origin }
    Invoke-Cek 'Worktree rilis' { git -C $repo worktree add --quiet --detach $wt $Ref }
    $commitErp = (git -C $wt log --oneline -1)
    Write-Host "   erp-azhan: $commitErp"
  }

  if ($Bagian -contains 'api') {
    $out = Join-Path $kerja 'api'
    New-Item -ItemType Directory -Force (Join-Path $out 'bin'), (Join-Path $out 'migrations') | Out-Null
    $env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    try {
      Push-Location $wt
      Invoke-Cek 'Build erp-api' { go build -trimpath -ldflags '-s -w' -o (Join-Path $out 'bin/erp-api') ./cmd/api }
      Invoke-Cek 'Build migrate' { go build -trimpath -o (Join-Path $out 'bin/migrate') migrations/run.go }
    } finally {
      Pop-Location
      Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
    }
    Copy-Item (Join-Path $wt 'migrations\*.sql') (Join-Path $out 'migrations')
    Invoke-Cek 'Paket api' { tar -czf (Join-Path $paket 'api.tgz') -C $out bin migrations }
  }

  if ($Bagian -contains 'office') {
    $fe = Join-Path $wt 'frontend'
    $env:VITE_API_BASE_URL = $ApiUrl
    try {
      Push-Location $fe
      Invoke-Cek 'npm ci dashboard' { npm ci --no-audit --no-fund }
      Invoke-Cek 'Build dashboard' { npm run build:master }
    } finally {
      Pop-Location
      Remove-Item Env:VITE_API_BASE_URL
    }
    Invoke-Cek 'Paket office' { tar -czf (Join-Path $paket 'office.tgz') -C (Join-Path $fe 'master-dashboard\dist') . }
  }

  if ($web) {
    if (-not (Test-Path (Join-Path $RepoWeb '.git'))) { throw "Repo azhan-booking tidak ditemukan: $RepoWeb" }
    Invoke-Cek "Ambil $Ref azhan-booking" { git -C $RepoWeb fetch --quiet origin }
    Write-Host "   azhan-booking: $(git -C $RepoWeb log --oneline -1 $Ref)"
    foreach ($w in $web) {
      Invoke-Cek "Paket $w" { git -C $RepoWeb archive --format=tar.gz -o (Join-Path $paket "$w.tgz") $Ref }
    }
  }

  Copy-Item (Join-Path $repo 'scripts\production\*.sh') $paket
  $bundel = Join-Path $kerja 'rilis-bundel.tar'
  Invoke-Cek 'Bundel' { tar -cf $bundel -C $paket . }

  if ($HanyaBangun) {
    New-Item -ItemType Directory -Force $HanyaBangun | Out-Null
    Copy-Item $bundel $HanyaBangun
    Write-Host "Paket disimpan di $(Join-Path $HanyaBangun 'rilis-bundel.tar'). Server tidak dihubungi." -ForegroundColor Green
    return
  }

  Invoke-Ulang 'Unggah' { scp @ssh $bundel "${Server}:rilis-bundel.tar" }

  $perintah = 'set -e; mkdir -p ~/rilis; tar xf ~/rilis-bundel.tar -C ~/rilis; rm -f ~/rilis-bundel.tar; chmod 700 ~/rilis/*.sh'
  if ($Bagian -contains 'api') { $perintah += '; bash ~/rilis/rilis-api.sh' }
  if ($Bagian -contains 'office') { $perintah += '; bash ~/rilis/rilis-office.sh' }
  if ($web) {
    # Build web berurutan (satu per satu, memori server terbatas); brand berikutnya dilewati bila satu gagal.
    # Tanpa tanda kutip ganda: PowerShell 5.1 merusaknya saat meneruskan argumen ke ssh.
    $daftar = $web -join ' '
    $perintah += "; rm -f ~/rilis/*.log; nohup bash -c 'for w in $daftar; do bash ~/rilis/rilis-web.sh `$w > ~/rilis/`$w.log 2>&1 < /dev/null || break; done' > /dev/null 2>&1 & echo Build web $daftar berjalan di latar belakang"
  }
  Invoke-Cek 'Jalankan di server' { ssh @ssh $Server $perintah }

  foreach ($w in $web) {
    # Satu koneksi per menit, maksimal 15 menit per brand.
    for ($i = 1; $i -le 15; $i++) {
      Start-Sleep -Seconds 60
      $log = (ssh @ssh $Server "cat ~/rilis/$w.log 2>/dev/null") -join "`n"
      if ($log -match '(?m)^EXIT (\d+)') {
        ($log -split "`n") | Select-Object -Last 40 | ForEach-Object { Write-Host $_ }
        if ($Matches[1] -ne '0') { throw "Build web $w gagal. Situs tetap memakai versi lama." }
        Write-Host ''
        Write-Host "Langkah terakhir: aaPanel > Website > Node.js Project > $($proyekWeb[$w]) > Modify > Service status > Restart." -ForegroundColor Yellow
        break
      }
      Write-Host "   menunggu build web $w ($i menit)"
      if ($i -eq 15) { throw "Build web $w belum selesai setelah 15 menit. Cek ~/rilis/$w.log di server." }
    }
  }
  Write-Host 'Rilis selesai.' -ForegroundColor Green
}
finally {
  if (Test-Path $wt) {
    try { git -C $repo worktree remove --force $wt } catch { Write-Host "Worktree $wt tidak terhapus: $_" }
  }
  Remove-Item -Recurse -Force $kerja -ErrorAction SilentlyContinue
}
