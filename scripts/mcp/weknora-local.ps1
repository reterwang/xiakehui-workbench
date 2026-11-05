[CmdletBinding()]
param(
    [ValidateSet('tools', 'call')][string]$Action = 'tools',
    [string]$Tool,
    [string]$ArgumentsFile,
    [ValidateRange(5, 600)][int]$TimeoutSeconds = 180,
    [string]$ConfigFile,
    [switch]$AllowMutation
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$OutputEncoding = [Text.UTF8Encoding]::new($false)
if (-not $ConfigFile) { $ConfigFile = Join-Path $PSScriptRoot '../../.standard-runtime/mcp-local/connection.json' }
if (-not (Test-Path -LiteralPath $ConfigFile)) { throw 'Missing local configuration. See docs/integrations/weknora-mcp-local.md.' }
$config = Get-Content -LiteralPath $ConfigFile -Raw -Encoding UTF8 | ConvertFrom-Json
$url = $config.url
$token = $config.token
$parsedUrl = [Uri]$url
if ($parsedUrl.Scheme -notin @('http','https') -or $parsedUrl.UserInfo -or -not $token) { throw 'Invalid MCP configuration.' }
$headers = @{Authorization="Bearer $token"; Accept='application/json, text/event-stream'}
$token = $null
$credential = $null
$script:requestId = 0

function Send-Mcp([string]$Method, $Parameters, [switch]$Notification) {
    $payload = @{jsonrpc='2.0'; method=$Method}
    if ($null -ne $Parameters) { $payload.params = $Parameters }
    if (-not $Notification) { $script:requestId++; $payload.id = $script:requestId }
    $json = $payload | ConvertTo-Json -Depth 80 -Compress
    try {
        $response = Invoke-WebRequest -UseBasicParsing -Uri $url -Method Post -Headers $headers `
            -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes($json)) `
            -TimeoutSec $TimeoutSeconds -MaximumRedirection 0
    } catch {
        $statusCode = 'network/timeout'
        if ($_.Exception.Response) { $statusCode = [string][int]$_.Exception.Response.StatusCode }
        # Do not emit request objects or authentication headers in error output.
        throw "MCP request failed ($Method; HTTP $statusCode). Check network, credentials and server status. A timeout does not prove the operation was not executed."
    }
    $session = $response.Headers['Mcp-Session-Id']
    if ($session) { $headers['Mcp-Session-Id'] = [string]($session -join '') }
    if ($Notification) { return $null }
    # Windows PowerShell 5 assumes a legacy encoding when JSON has no charset.
    # MCP JSON and event-stream responses use UTF-8; decode the original bytes.
    $rawStream = $response.RawContentStream
    $buffer = [IO.MemoryStream]::new()
    try {
        $rawStream.Position = 0
        $rawStream.CopyTo($buffer)
        $content = [Text.Encoding]::UTF8.GetString($buffer.ToArray())
    } finally { $buffer.Dispose() }
    try {
        if ($content.TrimStart().StartsWith('{')) { $rpc = $content | ConvertFrom-Json }
        else {
            $rpc = $null
            foreach ($eventBlock in ($content -split '\r?\n\r?\n')) {
                $dataLines = @($eventBlock -split '\r?\n' | Where-Object { $_ -match '^data:' } | ForEach-Object { $_ -replace '^data:\s?', '' })
                if (-not $dataLines.Count) { continue }
                $item = ($dataLines -join "`n") | ConvertFrom-Json
                if ($null -ne $item.id -and $item.id -eq $payload.id) { $rpc = $item; break }
            }
            if ($null -eq $rpc) { throw 'Missing matching response.' }
        }
    } catch { throw 'MCP returned an unreadable response or no matching result.' }
    if ($rpc.error) { throw "MCP protocol error $($rpc.error.code): $($rpc.error.message)" }
    return $rpc.result
}

try {
    $init = Send-Mcp 'initialize' @{protocolVersion='2024-11-05';capabilities=@{};clientInfo=@{name='codex-weknora-skill';version='1.0'}}
    $headers['MCP-Protocol-Version'] = $init.protocolVersion
    $null = Send-Mcp 'notifications/initialized' $null -Notification
    $catalog = Send-Mcp 'tools/list' @{}
    if ($Action -eq 'tools') {
        @{server=$init.serverInfo; tools=$catalog.tools} | ConvertTo-Json -Depth 80
        return
    }
    if (-not $Tool) { throw '-Tool is required for call.' }
    $definition = @($catalog.tools | Where-Object { $_.name -eq $Tool })
    if ($definition.Count -ne 1) { throw "Tool '$Tool' is not available for this connection. Use -Action tools." }
    # Known retrieval and QA tools can be selected directly. Unknown tools require explicit authorization.
    $queryTools = @('ask_wiki','ask_rag','ask','list_knowledge_bases','search_knowledge_bases',
        'get_knowledge_base','get_knowledge','list_knowledge','hybrid_search','search_knowledge',
        'wiki_search','wiki_read_page','wiki_read_source_doc','wiki_index','read_document','list_documents','grep_chunks')
    if ($Tool -notin $queryTools -and -not $AllowMutation) {
        throw "Tool '$Tool' may change data. Confirm user authorization and specify -AllowMutation."
    }
    $arguments = @{}
    if ($ArgumentsFile) {
        $arguments = Get-Content -LiteralPath $ArgumentsFile -Raw -Encoding UTF8 | ConvertFrom-Json
        if ($null -eq $arguments -or $arguments -isnot [PSCustomObject]) { throw 'Arguments file must contain a JSON object.' }
    }
    $watch = [Diagnostics.Stopwatch]::StartNew()
    $result = Send-Mcp 'tools/call' @{name=$Tool; arguments=$arguments}
    @{tool=$Tool; elapsed_seconds=[math]::Round($watch.Elapsed.TotalSeconds,2); result=$result} | ConvertTo-Json -Depth 80
    if ($result.isError) { exit 2 }
} finally {
    $headers.Clear()
    $secure = $null
}
