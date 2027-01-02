# Uji instaler di Windows sungguhan: pasang lewat pasang.ps1, buka, tolak saat masih terbuka,
# pasang ulang, lalu copot. Dijalankan oleh .github/workflows/instaler.yml di mesin sekali pakai.
param([Parameter(Mandatory)][string]$Sumber, [Parameter(Mandatory)][string]$Tangkapan)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$nama = 'Aether CBT Proctor'
$folder = "$env:ProgramFiles\Aether CBT\$nama"
$exe = "$folder\$nama.exe"
$copot = "$folder\uninstall.exe"
$kunci = 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Aether CBTAether CBT Proctor'
$profil = "$env:APPDATA\AetherCBT"
$akar = Resolve-Path "$PSScriptRoot\..\.."
New-Item -ItemType Directory -Force $Tangkapan | Out-Null

function Pastikan($syarat, $pesan) { if (-not $syarat) { throw "GAGAL: $pesan" }; Write-Host "ok: $pesan" }
function Tunggu($syarat, $pesan, $detik = 40) {
    for ($i = 0; $i -lt $detik * 2; $i++) { if (& $syarat) { Write-Host "ok: $pesan"; return }; Start-Sleep -Milliseconds 500 }
    throw "GAGAL: $pesan"
}
function Potret($berkas) {
    $b = [Windows.Forms.Screen]::PrimaryScreen.Bounds
    $i = New-Object Drawing.Bitmap $b.Width, $b.Height
    [Drawing.Graphics]::FromImage($i).CopyFromScreen(0, 0, 0, 0, $i.Size)
    $i.Save("$Tangkapan\$berkas.png")
    # Salinan kecil di log, untuk pemeriksa yang tidak bisa mengunduh artefak.
    $m = New-Object IO.MemoryStream
    $i.Save($m, [Drawing.Imaging.ImageFormat]::Jpeg)
    Write-Host "::group::gambar $berkas"; Write-Host ('JPEG:' + [Convert]::ToBase64String($m.ToArray())); Write-Host '::endgroup::'
}
function Pasang { $env:AETHER_SUMBER = $Sumber; (Get-Content -Raw "$akar\pasang.ps1" | Invoke-Expression) 6>&1 | Out-String | Tee-Object -Variable keluar | Write-Host; $keluar }
function Buka {
    $script:p = Start-Process $exe -PassThru
    Tunggu { $script:p.Refresh(); $script:p.MainWindowTitle -eq $nama } 'jendela aplikasi terbuka'
}

$instaler = Get-ChildItem "$Sumber\*-instaler.exe" | Select-Object -First 1
$g = Start-Process $instaler.FullName -PassThru
Start-Sleep 5; Potret '1-instaler'; $g | Stop-Process

Pastikan ((Pasang) -match 'terpasang') 'pasang.ps1 memasang aplikasi'
Pastikan (Test-Path $exe) 'program ada di foldernya'
Pastikan (Test-Path "$folder\LICENSE.txt") 'lisensi ikut terpasang'
Pastikan ((Get-ItemProperty $kunci).DisplayName -eq $nama) 'terdaftar di daftar aplikasi Windows'
Pastikan (Test-Path "$([Environment]::GetFolderPath('CommonPrograms'))\$nama.lnk") 'pintasan menu Start ada'
Pastikan ((netsh advfirewall firewall show rule name="Aether CBT Proctor" dir=in | Out-String) -match 'Allow') 'izin firewall ada'
Buka; Start-Sleep 8; Potret '2-aplikasi'
Pastikan ((Pasang) -match 'masih berjalan') 'pemasangan ditolak saat aplikasi terbuka'
$script:p.Refresh(); Pastikan (-not $script:p.HasExited) 'aplikasi yang terbuka tidak dimatikan'
Pastikan (Test-Path $profil) 'folder data dibuat'
$script:p | Stop-Process; Start-Sleep 3
Pastikan ((Pasang) -match 'terpasang') 'pasang ulang di atas versi yang ada'
Set-Content "$folder\milik-operator.txt" 'x'
Start-Process $copot '/S'
Tunggu { -not (Test-Path $exe) -and -not (Test-Path $kunci) -and -not (Test-Path $copot) } 'aplikasi tercopot'
Pastikan (Test-Path "$folder\milik-operator.txt") 'berkas lain di folder itu tidak ikut terhapus'
Pastikan (Test-Path $profil) 'data ujian tidak ikut terhapus'
Pastikan ((netsh advfirewall firewall show rule name="Aether CBT Proctor" dir=in | Out-String) -notmatch 'Allow') 'izin firewall ikut dihapus'
exit 0 # netsh memberi kode 1 saat izinnya memang sudah tidak ada
