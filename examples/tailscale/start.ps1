# Starts dstask-web and makes it available to your own devices with "tailscale serve".
# Ctrl+C ends both. Copy this file and adapt the settings; see "HTTPS with Tailscale" in the README.
#
# Run it in its own process, so that the variables below do not stay in your PowerShell window:
#   powershell -ExecutionPolicy Bypass -File .\start.ps1
param(
    [string]$Bin = "$env:LOCALAPPDATA\Programs\dstask-web\dstask-web.exe", # path of the program
    [int]$Port = 8080,                               # local port of the app
    [int]$HttpsPort = 443                            # port of the HTTPS address; another one such as 8443 if 443 is in use
)
$ErrorActionPreference = 'Stop'

# ---- Optional: environment variables of the app ----
# SECURITY: a password in this file is readable by everyone who can read the file, its
# backups and copies (OneDrive!). Better: a user with a passwordHash in
# %USERPROFILE%\.dstask-ui\config.yaml. If you use it anyway: keep the file in a folder
# that only you can read, use the password nowhere else, never commit it.
# $env:DSTWEB_USER = 'alice'
# $env:DSTWEB_PASS = 'your-password'
# Or enter the password at each start, without storing it:
# $env:DSTWEB_PASS = [Net.NetworkCredential]::new('', (Read-Host 'Password for dstask-web' -AsSecureString)).Password
#
# $env:DSTWEB_DSTASK_BIN = 'C:\tools\dstask.exe'
# $env:DSTWEB_LOG_LEVEL = 'info'

# ---- Start ----
function Get-Status([string]$Path, [hashtable]$Headers = @{}) {
    try {
        $request = [Net.WebRequest]::Create("http://127.0.0.1:$Port$Path")
        $request.Proxy = $null
        $request.Timeout = 5000
        $request.AllowAutoRedirect = $false
        foreach ($name in $Headers.Keys) { $request.Headers.Add($name, $Headers[$name]) }
        $response = $request.GetResponse()
        $code = [int]$response.StatusCode
        $response.Close()
        return $code
    } catch {
        $e = $_.Exception
        while ($e -and -not ($e -is [Net.WebException])) { $e = $e.InnerException }
        if ($e -and $e.Response) { return [int]$e.Response.StatusCode }
        return 0
    }
}

$app = $null
try {
    if (-not (Get-Command $Bin -ErrorAction SilentlyContinue)) { throw "$Bin was not found. Use -Bin PATH." }
    $tailscale = (Get-Command tailscale -ErrorAction SilentlyContinue).Source
    if (-not $tailscale) { $tailscale = "$env:ProgramFiles\Tailscale\tailscale.exe" }
    if (-not (Get-Command $tailscale -ErrorAction SilentlyContinue)) { throw 'Tailscale was not found.' }
    & $tailscale status | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Tailscale is not connected.' }

    # Only this computer can reach the app directly
    $app = Start-Process -FilePath $Bin -ArgumentList '-listen', "127.0.0.1:$Port" -NoNewWindow -PassThru
    $ready = $false
    foreach ($i in 1..60) { # a first start may download dstask
        if ($app.HasExited) { throw 'dstask-web did not start, see the message above.' }
        if ((Get-Status '/healthz') -eq 200) { $ready = $true; break }
        Start-Sleep -Seconds 1
    }
    if (-not $ready) { throw 'dstask-web does not answer.' }
    Start-Sleep -Seconds 1 # if another program answered, the app has ended by now
    if ($app.HasExited) { throw "Another program uses port $Port." }

    # The app cannot know that Tailscale makes it available to other devices
    $user = if ($env:DSTWEB_USER) { $env:DSTWEB_USER } else { 'admin' }
    $login = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes("${user}:admin"))
    if ((Get-Status '/version' @{ Authorization = "Basic $login" }) -eq 200) {
        throw 'Refusing to serve dstask-web with the default password. Set your own first.'
    }

    $status = & $tailscale serve status
    if ($status -match "proxy http://(127\.0\.0\.1|localhost):$Port/?$") {
        Write-Host "Tailscale already serves port $Port permanently (tailscale serve --bg):"
        $status | Write-Host
        $app.WaitForExit()
    } else {
        # Ends with this script. Never use "tailscale funnel": it opens the app to the internet
        & $tailscale serve "--https=$HttpsPort" $Port
        if ($LASTEXITCODE -ne 0) { throw 'tailscale serve failed, see the message above.' }
    }
} catch {
    Write-Host $_.Exception.Message -ForegroundColor Red
    exit 1
} finally {
    if ($app -and -not $app.HasExited) { Stop-Process -Id $app.Id }
}
