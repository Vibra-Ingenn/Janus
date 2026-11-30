param(
    [int]$Port = 8995,
    [string]$Model = "local",
    [switch]$Save,
    [string]$Note = ""
)

$ErrorActionPreference = "Stop"
$base = "http://127.0.0.1:$Port"
$prompt = "Write a 300-word story about a lighthouse."
$body = @{
    model = $Model
    messages = @(@{ role = "user"; content = $prompt })
    max_tokens = 128
    temperature = 0
    stream = $true
} | ConvertTo-Json -Depth 5

function Measure-Run
{
    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    $first = $null
    $tokens = 0
    $req = [System.Net.HttpWebRequest]::Create("$base/v1/chat/completions")
    $req.Method = "POST"
    $req.ContentType = "application/json; charset=utf-8"
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($body)
    $req.ContentLength = $bytes.Length
    $stream = $req.GetRequestStream()
    $stream.Write($bytes, 0, $bytes.Length)
    $stream.Close()
    $resp = $req.GetResponse()
    $reader = New-Object System.IO.StreamReader($resp.GetResponseStream())
    while (-not $reader.EndOfStream)
    {
        $line = $reader.ReadLine()
        if (-not $line) { continue }
        if ($line -notmatch '^data: ') { continue }
        $payload = $line.Substring(6).Trim()
        if ($payload -eq "[DONE]") { break }
        $chunk = $payload | ConvertFrom-Json
        $delta = $chunk.choices[0].delta.content
        if ($null -eq $delta -or $delta -eq "") { continue }
        if ($null -eq $first)
        {
            $first = $sw.Elapsed.TotalSeconds
        }
        $tokens++
    }
    $reader.Close()
    $resp.Close()
    if ($tokens -le 1 -or $null -eq $first)
    {
        return @{ tps = 0.0; tokens = $tokens; note = "no generation tokens" }
    }
    $gen = $tokens - 1
    $dur = $sw.Elapsed.TotalSeconds - $first
    if ($dur -le 0) { $dur = 0.001 }
    return @{ tps = [math]::Round($gen / $dur, 2); tokens = $tokens; seconds = [math]::Round($dur, 3) }
}

$runs = @()
1..3 | ForEach-Object {
    $r = Measure-Run
    Write-Output ("Run {0}: {1} tok/s ({2} tokens in {3}s after first)" -f $_, $r.tps, ($r.tokens - 1), $r.seconds)
    $runs += $r.tps
}
$sorted = $runs | Sort-Object
$median = $sorted[1]
Write-Output ("Median answer speed: {0} tok/s" -f $median)

if ($Save)
{
    $repo = Split-Path $PSScriptRoot -Parent
    $csv = Join-Path $repo "docs\speed_history.csv"
    $pin = "unknown"
    $pinFile = Join-Path $repo "lib\windows\ENGINE_PIN.txt"
    if (Test-Path $pinFile)
    {
        $pin = ((Get-Content $pinFile -Raw) -split "`n" | Select-Object -First 1).Trim()
    }
    $ver = "0.3.0-dev"
    $verGo = Join-Path $repo "cmd\janus\version.go"
    if (Test-Path $verGo)
    {
        if ((Get-Content $verGo -Raw) -match 'AppVersion\s*=\s*"([^"]+)"') { $ver = $Matches[1] }
    }
    if (-not (Test-Path $csv))
    {
        "date,version,engine_pin,gpu,model,gpu_layers,ctx,prompt_tps,answer_tps,note" | Set-Content $csv -Encoding utf8
    }
    $line = ('{0},{1},"{2}","NVIDIA RTX 5070 Ti Laptop GPU","{3}",,, ,{4},"{5}"' -f (
        (Get-Date -Format "yyyy-MM-dd"),
        $ver,
        ($pin -replace '"', '""'),
        ($Model -replace '"', '""'),
        $median,
        ($Note -replace '"', '""')
    ))
    Add-Content $csv $line -Encoding utf8
    Write-Output "Appended to $csv"
}
