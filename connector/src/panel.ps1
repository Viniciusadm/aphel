$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[System.Windows.Forms.Application]::EnableVisualStyles()

$exe = $env:APHEL_CONNECTOR_EXE
$cfg = $env:APHEL_CONNECTOR_CONFIG
$pt = (Get-UICulture).Name -like 'pt*'
function T([string]$portuguese, [string]$english) { if ($pt) { $portuguese } else { $english } }

function Color([string]$hex) { [System.Drawing.ColorTranslator]::FromHtml($hex) }
$ink = Color '#0F172A'
$muted = Color '#64748B'
$line = Color '#E2E8F0'
$surface = Color '#F8FAFC'
$accent = Color '#2563EB'
$font = New-Object System.Drawing.Font('Segoe UI', 10)
$bold = New-Object System.Drawing.Font('Segoe UI Semibold', 10)
$title = New-Object System.Drawing.Font('Segoe UI Semibold', 15)
$small = New-Object System.Drawing.Font('Segoe UI', 9)
$mono = New-Object System.Drawing.Font('Consolas', 9.5)

function Quote([string]$value) { '"' + ($value -replace '"', '\"') + '"' }
function Arguments([string[]]$values) { ((@('--config', $cfg) + $values) | ForEach-Object { Quote $_ }) -join ' ' }

function Invoke-Connector([string[]]$values) {
    $info = New-Object System.Diagnostics.ProcessStartInfo
    $info.FileName = $exe
    $info.Arguments = Arguments $values
    $info.UseShellExecute = $false
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true
    $info.CreateNoWindow = $true
    $info.StandardOutputEncoding = [System.Text.Encoding]::UTF8
    $info.StandardErrorEncoding = [System.Text.Encoding]::UTF8
    $process = [System.Diagnostics.Process]::Start($info)
    $errors = $process.StandardError.ReadToEndAsync()
    $output = $process.StandardOutput.ReadToEnd()
    $process.WaitForExit()
    [pscustomobject]@{ Code = $process.ExitCode; Out = $output; Err = $errors.Result }
}

function Invoke-Admin([string[]]$values) {
    if ($script:status -and $script:status.elevated) {
        $result = Invoke-Connector $values
        if ($result.Code -ne 0) { Show-Error (($result.Err -split "`n" | Where-Object { $_ -match 'error:' }) -join "`n") }
        return $result.Code -eq 0
    }
    try {
        $process = Start-Process -FilePath $exe -ArgumentList (Arguments $values) -Verb RunAs -WindowStyle Hidden -Wait -PassThru
    } catch {
        return $false
    }
    if ($process.ExitCode -ne 0) {
        Show-Error (T 'A ação não terminou. Veja o log do conector para o motivo.' 'The action did not finish. See the connector log for the reason.')
    }
    return $process.ExitCode -eq 0
}

function Show-Error([string]$message) {
    if (-not $message) { $message = T 'Algo deu errado.' 'Something went wrong.' }
    [void][System.Windows.Forms.MessageBox]::Show($form, $message, 'Aphel Connector', 'OK', 'Warning')
}

function New-Label([string]$text, [int]$x, [int]$y, [int]$width, $labelFont = $font, $color = $ink) {
    $label = New-Object System.Windows.Forms.Label
    $label.Text = $text
    $label.Location = New-Object System.Drawing.Point($x, $y)
    $label.Size = New-Object System.Drawing.Size($width, 22)
    $label.Font = $labelFont
    $label.ForeColor = $color
    $label
}

function New-Button([string]$text, [int]$x, [int]$y, [int]$width, [bool]$primary = $false) {
    $button = New-Object System.Windows.Forms.Button
    $button.Text = $text
    $button.Location = New-Object System.Drawing.Point($x, $y)
    $button.Size = New-Object System.Drawing.Size($width, 34)
    $button.FlatStyle = 'Flat'
    $button.Font = $bold
    $button.Cursor = [System.Windows.Forms.Cursors]::Hand
    if ($primary) {
        $button.BackColor = $accent
        $button.ForeColor = [System.Drawing.Color]::White
        $button.FlatAppearance.BorderSize = 0
    } else {
        $button.BackColor = [System.Drawing.Color]::White
        $button.ForeColor = $ink
        $button.FlatAppearance.BorderColor = Color '#CBD5E1'
    }
    $button
}

function New-Input([int]$x, [int]$y, [int]$width) {
    $box = New-Object System.Windows.Forms.TextBox
    $box.Location = New-Object System.Drawing.Point($x, $y)
    $box.Size = New-Object System.Drawing.Size($width, 28)
    $box.Font = $font
    $box.BorderStyle = 'FixedSingle'
    $box
}

$form = New-Object System.Windows.Forms.Form
$form.Text = 'Aphel Connector'
$form.ClientSize = New-Object System.Drawing.Size(760, 580)
$form.StartPosition = 'CenterScreen'
$form.FormBorderStyle = 'FixedSingle'
$form.MaximizeBox = $false
$form.BackColor = [System.Drawing.Color]::White
$form.Font = $font
$form.AutoScaleMode = 'Dpi'
try { $form.Icon = [System.Drawing.Icon]::ExtractAssociatedIcon($exe) } catch {}

$header = New-Object System.Windows.Forms.Panel
$header.Dock = 'Top'
$header.Height = 84
$header.BackColor = $ink
$form.Controls.Add($header)

$heading = New-Label 'Aphel Connector' 24 16 420 $title ([System.Drawing.Color]::White)
$heading.Height = 32
$header.Controls.Add($heading)
$subtitle = New-Label '' 26 50 520 $small (Color '#94A3B8')
$header.Controls.Add($subtitle)

$pill = New-Object System.Windows.Forms.Label
$pill.AutoSize = $false
$pill.TextAlign = 'MiddleCenter'
$pill.Font = $bold
$pill.Size = New-Object System.Drawing.Size(170, 30)
$pill.Location = New-Object System.Drawing.Point(566, 27)
$header.Controls.Add($pill)

$tabs = New-Object System.Windows.Forms.TabControl
$tabs.Location = New-Object System.Drawing.Point(16, 100)
$tabs.Size = New-Object System.Drawing.Size(728, 464)
$tabs.Font = $font
$tabs.Padding = New-Object System.Drawing.Point(16, 6)
$form.Controls.Add($tabs)

function New-Tab([string]$text) {
    $page = New-Object System.Windows.Forms.TabPage
    $page.Text = $text
    $page.BackColor = [System.Drawing.Color]::White
    $page.Padding = New-Object System.Windows.Forms.Padding(12)
    [void]$tabs.TabPages.Add($page)
    $page
}

$connection = New-Tab (T 'Conexão' 'Connection')
$uploads = New-Tab (T 'Envios recentes' 'Recent files')
$diagnosis = New-Tab (T 'Diagnóstico' 'Diagnosis')

$connection.Controls.Add((New-Label (T 'Endereço do Aphel' 'Aphel address') 20 18 300 $bold))
$url = New-Input 20 44 670
$connection.Controls.Add($url)
$connection.Controls.Add((New-Label (T 'Token do conector' 'Connector token') 20 84 300 $bold))
$token = New-Input 20 110 560
$token.UseSystemPasswordChar = $true
$connection.Controls.Add($token)
$reveal = New-Object System.Windows.Forms.CheckBox
$reveal.Text = T 'Mostrar' 'Show'
$reveal.Location = New-Object System.Drawing.Point(594, 112)
$reveal.Size = New-Object System.Drawing.Size(100, 24)
$reveal.Add_CheckedChanged({ $token.UseSystemPasswordChar = -not $reveal.Checked })
$connection.Controls.Add($reveal)
$hint = New-Label (T 'Crie o conector e copie o token em Integrações › Conectores locais, no Aphel.' 'Create the connector and copy its token in Integrations › Local connectors, in Aphel.') 20 142 670 $small $muted
$connection.Controls.Add($hint)

$save = New-Button (T 'Salvar e reiniciar' 'Save and restart') 20 176 180 $true
$connection.Controls.Add($save)
$test = New-Button (T 'Testar conexão' 'Test connection') 212 176 160
$connection.Controls.Add($test)

$divider = New-Object System.Windows.Forms.Label
$divider.BorderStyle = 'Fixed3D'
$divider.Location = New-Object System.Drawing.Point(20, 232)
$divider.Size = New-Object System.Drawing.Size(670, 2)
$connection.Controls.Add($divider)

$connection.Controls.Add((New-Label (T 'Serviço do Windows' 'Windows service') 20 250 300 $bold))
$serviceText = New-Label '' 20 276 670 $font $muted
$serviceText.Height = 40
$connection.Controls.Add($serviceText)
$startButton = New-Button (T 'Iniciar' 'Start') 20 320 120
$stopButton = New-Button (T 'Parar' 'Stop') 152 320 120
$restartButton = New-Button (T 'Reiniciar' 'Restart') 284 320 120
$installButton = New-Button (T 'Instalar serviço' 'Install service') 20 320 170 $true
foreach ($button in @($startButton, $stopButton, $restartButton, $installButton)) { $connection.Controls.Add($button) }

$openFolder = New-Object System.Windows.Forms.LinkLabel
$openFolder.Text = T 'Abrir pasta da configuração' 'Open the configuration folder'
$openFolder.Location = New-Object System.Drawing.Point(20, 380)
$openFolder.Size = New-Object System.Drawing.Size(240, 22)
$openFolder.LinkColor = $accent
$connection.Controls.Add($openFolder)
$openLog = New-Object System.Windows.Forms.LinkLabel
$openLog.Text = T 'Abrir o log' 'Open the log'
$openLog.Location = New-Object System.Drawing.Point(280, 380)
$openLog.Size = New-Object System.Drawing.Size(200, 22)
$openLog.LinkColor = $accent
$connection.Controls.Add($openLog)

$summary = New-Label '' 16 14 520 $font $muted
$uploads.Controls.Add($summary)
$refresh = New-Button (T 'Atualizar' 'Refresh') 572 8 120
$uploads.Controls.Add($refresh)
$list = New-Object System.Windows.Forms.ListView
$list.View = 'Details'
$list.FullRowSelect = $true
$list.GridLines = $false
$list.HeaderStyle = 'Nonclickable'
$list.BorderStyle = 'FixedSingle'
$list.Location = New-Object System.Drawing.Point(16, 52)
$list.Size = New-Object System.Drawing.Size(676, 360)
$list.Font = $font
[void]$list.Columns.Add((T 'Quando' 'When'), 130)
[void]$list.Columns.Add((T 'Situação' 'Result'), 110)
[void]$list.Columns.Add((T 'Arquivo' 'File'), 260)
[void]$list.Columns.Add((T 'Detalhe' 'Detail'), 170)
$uploads.Controls.Add($list)

$runCheck = New-Button (T 'Rodar diagnóstico' 'Run diagnosis') 16 8 180 $true
$diagnosis.Controls.Add($runCheck)
$checkHint = New-Label (T 'Testa a conexão, as pastas e os sistemas locais, sem enviar nada.' 'Tests the connection, the folders and the local systems without sending anything.') 210 15 480 $small $muted
$diagnosis.Controls.Add($checkHint)
$output = New-Object System.Windows.Forms.TextBox
$output.Multiline = $true
$output.ReadOnly = $true
$output.ScrollBars = 'Both'
$output.WordWrap = $false
$output.BackColor = $surface
$output.ForeColor = $ink
$output.BorderStyle = 'FixedSingle'
$output.Font = $mono
$output.Location = New-Object System.Drawing.Point(16, 52)
$output.Size = New-Object System.Drawing.Size(676, 360)
$diagnosis.Controls.Add($output)

$labels = @{
    accepted = @((T 'Aceito' 'Accepted'), '#15803D')
    pending = @((T 'Pendente' 'Pending'), '#B45309')
    rejected = @((T 'Recusado' 'Rejected'), '#B91C1C')
    error = @((T 'Erro' 'Error'), '#B91C1C')
    failed = @((T 'Falhou' 'Failed'), '#B91C1C')
    too_large = @((T 'Grande demais' 'Too large'), '#64748B')
    moved = @((T 'Movido' 'Moved'), '#15803D')
    move_failed = @((T 'Não movido' 'Not moved'), '#B91C1C')
}

function Set-Pill([string]$text, [string]$background, [string]$foreground) {
    $pill.Text = $text
    $pill.BackColor = Color $background
    $pill.ForeColor = Color $foreground
}

$script:status = $null
$script:loadedInputs = $false

function Refresh-Status {
    $result = Invoke-Connector @('status', '--json')
    try { $script:status = $result.Out | ConvertFrom-Json } catch { $script:status = $null }
    $state = if ($script:status) { $script:status.service } else { $null }
    if ($script:status) {
        $subtitle.Text = (T 'Versão ' 'Version ') + $script:status.version + '  ·  ' + $script:status.config_path
        if (-not $script:loadedInputs) {
            if ($script:status.url) { $url.Text = $script:status.url }
            if ($script:status.token) { $token.Text = $script:status.token }
            $script:loadedInputs = $true
        }
    }
    $installed = [bool]$state
    $installButton.Visible = -not $installed
    foreach ($button in @($startButton, $stopButton, $restartButton)) { $button.Visible = $installed }
    if ($script:status -and -not $script:status.configured) {
        Set-Pill (T 'Não configurado' 'Not configured') '#FEE2E2' '#991B1B'
        $serviceText.Text = T 'Preencha o endereço e o token e salve.' 'Fill in the address and the token and save.'
    } elseif (-not $installed) {
        Set-Pill (T 'Não instalado' 'Not installed') '#FEF3C7' '#92400E'
        $serviceText.Text = T 'O serviço não está instalado. Instale para o conector rodar sempre, mesmo sem ninguém logado.' 'The service is not installed. Install it so the connector always runs, even with nobody signed in.'
    } elseif ($state -eq 'running') {
        Set-Pill (T '●  Em execução' '●  Running') '#DCFCE7' '#166534'
        $serviceText.Text = T 'O conector está rodando e envia os arquivos novos das pastas vigiadas.' 'The connector is running and sends the new files of the watched folders.'
    } elseif ($state -eq 'stopped') {
        Set-Pill (T '■  Parado' '■  Stopped') '#FEE2E2' '#991B1B'
        $serviceText.Text = T 'O serviço está parado: nenhum arquivo é enviado.' 'The service is stopped: no file is sent.'
    } else {
        Set-Pill (T '…  Mudando' '…  Changing') '#E0E7FF' '#3730A3'
        $serviceText.Text = T 'O serviço está mudando de estado.' 'The service is changing state.'
    }
    $startButton.Enabled = $state -ne 'running'
    $stopButton.Enabled = $state -eq 'running'
}

function Refresh-Uploads {
    $result = Invoke-Connector @('history', '--json', '--limit', '300')
    $events = @()
    try { $events = @($result.Out | ConvertFrom-Json | ForEach-Object { $_ }) } catch {}
    $list.BeginUpdate()
    $list.Items.Clear()
    $today = 0
    foreach ($event in $events) {
        if (-not $event) { continue }
        $parsed = [DateTimeOffset]::MinValue
        if (-not [DateTimeOffset]::TryParse([string]$event.at, [System.Globalization.CultureInfo]::InvariantCulture, [System.Globalization.DateTimeStyles]::AssumeUniversal, [ref]$parsed)) { continue }
        $when = $parsed.LocalDateTime
        if ($when -gt (Get-Date).AddDays(-1)) { $today++ }
        $label = $labels[$event.status]
        if (-not $label) { $label = @($event.status, '#334155') }
        $item = New-Object System.Windows.Forms.ListViewItem($when.ToString('dd/MM HH:mm:ss'))
        $item.UseItemStyleForSubItems = $false
        $state = $item.SubItems.Add($label[0])
        $state.ForeColor = Color $label[1]
        $state.Font = $bold
        [void]$item.SubItems.Add([System.IO.Path]::GetFileName($event.path))
        [void]$item.SubItems.Add([string]$event.detail)
        $item.ToolTipText = $event.path
        [void]$list.Items.Add($item)
    }
    $list.ShowItemToolTips = $true
    $list.EndUpdate()
    if ($events.Count -eq 0) {
        $summary.Text = T 'Nenhum arquivo enviado ainda.' 'No file sent yet.'
    } else {
        $summary.Text = (T "$today arquivo(s) nas últimas 24 horas" "$today file(s) in the last 24 hours")
    }
}

function Run-Check {
    $tabs.SelectedTab = $diagnosis
    $output.Text = T 'Testando...' 'Testing...'
    $form.Cursor = [System.Windows.Forms.Cursors]::WaitCursor
    $form.Refresh()
    $result = Invoke-Connector @('check')
    $form.Cursor = [System.Windows.Forms.Cursors]::Default
    $text = $result.Out
    $failure = ($result.Err -split "`n" | Where-Object { $_ -match '^\s*error:' }) -join "`r`n"
    if ($failure) { $text = $text + "`r`n" + $failure }
    $output.Text = ($text -replace "(?<!`r)`n", "`r`n").Trim()
    if ($result.Code -eq 0) {
        $output.ForeColor = $ink
    } else {
        $output.ForeColor = Color '#B91C1C'
    }
}

$save.Add_Click({
    $address = $url.Text.Trim()
    $secret = $token.Text.Trim()
    if (-not $address) { Show-Error (T 'Preencha o endereço do Aphel.' 'Fill in the Aphel address.'); return }
    if (-not $secret.StartsWith('apc_')) { Show-Error (T 'O token do conector começa com apc_.' 'The connector token starts with apc_.'); return }
    if (Invoke-Admin @('setup', '--url', $address, '--token', $secret, '--restart')) {
        $script:loadedInputs = $false
        Refresh-Status
        [void][System.Windows.Forms.MessageBox]::Show($form, (T 'Configuração salva.' 'Configuration saved.'), 'Aphel Connector', 'OK', 'Information')
    }
})
$test.Add_Click({ Run-Check })
$runCheck.Add_Click({ Run-Check })
$startButton.Add_Click({ [void](Invoke-Admin @('start')); Refresh-Status })
$stopButton.Add_Click({ [void](Invoke-Admin @('stop')); Refresh-Status })
$restartButton.Add_Click({ [void](Invoke-Admin @('restart')); Refresh-Status })
$installButton.Add_Click({
    if (Invoke-Admin @('install')) {
        $script:cfg = Join-Path $env:ProgramData 'Aphel\Connector\config.toml'
        $script:loadedInputs = $false
    }
    Refresh-Status
})
$refresh.Add_Click({ Refresh-Uploads })
$openFolder.Add_LinkClicked({ Start-Process explorer.exe -ArgumentList (Quote (Split-Path -Parent $cfg)) })
$openLog.Add_LinkClicked({
    $log = Join-Path (Split-Path -Parent $cfg) 'connector.log'
    if (Test-Path $log) { Start-Process notepad.exe -ArgumentList (Quote $log) } else { Show-Error (T 'Ainda não há log.' 'There is no log yet.') }
})
$tabs.Add_SelectedIndexChanged({ if ($tabs.SelectedTab -eq $uploads) { Refresh-Uploads } })

$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 5000
$timer.Add_Tick({
    Refresh-Status
    if ($tabs.SelectedTab -eq $uploads) { Refresh-Uploads }
})
$form.Add_Shown({ Refresh-Status; $timer.Start() })
$form.Add_FormClosed({ $timer.Stop() })

[void]$form.ShowDialog()
