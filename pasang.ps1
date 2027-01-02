# Pasang atau perbarui Aether CBT Proctor di Windows 10/11 64-bit, dari PowerShell:
#
#   irm https://raw.githubusercontent.com/saroel01/Aether-CBT/main/pasang.ps1 | iex
#
# Pilihan, diisi sebelum perintah di atas:
#   $env:AETHER_VERSI = '2.1.0-rc.1'   pasang versi tertentu (bawaan: rilis terbaru)
#   $env:AETHER_SUMBER = 'D:\folder'   pakai folder atau alamat yang berisi daftar SHA-256 dan instalernya
#
# Skrip berjalan di jendela pengguna lewat iex, jadi tidak boleh memakai "exit".
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # Bilah kemajuan membuat unduhan di PowerShell 5 sangat lambat.
    $nama = 'Aether CBT Proctor'
    $repo = 'saroel01/Aether-CBT'
    $daftar = 'SHA256SUMS-desktop.txt'
    $pola = '^aether-cbt-proctor-[0-9A-Za-z.+-]+-windows-amd64-instaler\.exe$'

    function Ambil($sumber, $berkas, $tujuan) {
        if (Test-Path -LiteralPath $sumber -PathType Container) { Copy-Item -LiteralPath (Join-Path $sumber $berkas) $tujuan }
        else { Invoke-WebRequest -UseBasicParsing "$sumber/$berkas" -OutFile $tujuan }
    }

    $kerja = Join-Path ([IO.Path]::GetTempPath()) ('aether-' + [Guid]::NewGuid().ToString('N'))
    try {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        New-Item -ItemType Directory $kerja | Out-Null

        if ($env:AETHER_SUMBER) { $sumber = $env:AETHER_SUMBER.TrimEnd('/', '\') }
        elseif ($env:AETHER_VERSI) { $sumber = "https://github.com/$repo/releases/download/v" + $env:AETHER_VERSI.TrimStart('v') }
        else {
            try { $rilis = Invoke-RestMethod "https://api.github.com/repos/$repo/releases?per_page=20" }
            catch { throw "Rilis $nama tidak ditemukan. Periksa sambungan internet, atau lihat https://github.com/$repo/releases" }
            # Rilis terbaru yang memang berisi instaler.
            $alamat = $rilis | ForEach-Object { $_.assets } | Where-Object { $_.name -eq $daftar } | Select-Object -First 1
            if (-not $alamat) { throw "$nama belum punya rilis dengan instaler. Lihat https://github.com/$repo/releases" }
            $sumber = $alamat.browser_download_url -replace '/[^/]+$', ''
        }

        try { Ambil $sumber $daftar (Join-Path $kerja $daftar) } catch { throw "Daftar berkas rilis tidak bisa diambil dari $sumber" }
        $baris = Get-Content -LiteralPath (Join-Path $kerja $daftar) | Where-Object { ($_ -split '\s+', 2)[1] -match $pola } | Select-Object -First 1
        if (-not $baris) { throw 'Rilis ini belum punya instaler Windows.' }
        $sidik, $berkas = $baris -split '\s+', 2
        $instaler = Join-Path $kerja $berkas
        Write-Host "Mengunduh $berkas"
        try { Ambil $sumber $berkas $instaler } catch { throw 'Instaler tidak bisa diunduh. Coba lagi.' }
        if ((Get-FileHash -Algorithm SHA256 -LiteralPath $instaler).Hash -ne $sidik) { throw 'Unduhan rusak atau tidak utuh, jadi tidak dipasang. Coba lagi.' }

        Write-Host "Memasang $nama. Pilih Ya saat Windows meminta izin administrator."
        try { $proses = Start-Process -FilePath $instaler -ArgumentList '/S' -Verb RunAs -Wait -PassThru }
        catch { throw 'Izin administrator tidak diberikan, jadi tidak ada yang dipasang.' }
        switch ($proses.ExitCode) {
            0 { }
            3 { throw 'Microsoft WebView2 belum bisa dipasang. Sambungkan komputer ke internet, lalu ulangi perintahnya.' }
            4 { throw "$nama masih berjalan. Pastikan tidak ada ujian, hentikan server, tutup aplikasinya, lalu ulangi perintahnya." }
            { $_ -in 5, 64, 65 } { throw "$nama memerlukan Windows 10 atau 11 versi 64-bit." }
            default { throw "Pemasangan tidak selesai (kode $($proses.ExitCode))." }
        }
        Write-Host "$nama terpasang. Buka dari menu Start atau dari ikon di desktop." -ForegroundColor Green
    }
    catch { Write-Host $_.Exception.Message -ForegroundColor Red }
    finally { Remove-Item -LiteralPath $kerja -Recurse -Force -ErrorAction SilentlyContinue }
}
