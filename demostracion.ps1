# Requiere PowerShell 7. Crea datos de prueba en un proyecto de Compose separado.
$ErrorActionPreference = 'Stop'

function Compose {
    docker compose --project-name microservicios-demo --env-file .env.demostracion @args
    if ($LASTEXITCODE -ne 0) { throw "Falló Docker Compose ($LASTEXITCODE)." }
}

function Solicitar($puerto, $ruta, $metodo = 'GET', $datos, $esperado = 200) {
    $opciones = @{
        Uri = "http://127.0.0.1:${puerto}$ruta"
        Method = $metodo
        SkipHttpErrorCheck = $true
        TimeoutSec = 5
    }
    if ($null -ne $datos) {
        $opciones.ContentType = 'application/json; charset=utf-8'
        $opciones.Body = $datos | ConvertTo-Json -Compress
    }
    $respuesta = Invoke-WebRequest @opciones
    if ($respuesta.StatusCode -ne $esperado) {
        throw "$metodo $ruta devolvió $($respuesta.StatusCode). Se esperaba $esperado."
    }
    if ($esperado -ne 204) {
        if ($respuesta.Headers['Content-Type'] -notmatch 'application/json') {
            throw "$metodo $ruta debe responder JSON."
        }
        return ConvertFrom-Json -InputObject $respuesta.Content -NoEnumerate
    }
}

function EsperarServicios {
    foreach ($puerto in 8000..8003) {
        $limite = (Get-Date).AddSeconds(60)
        while ($true) {
            try {
                if ((Solicitar $puerto '/health').estado -eq 'ok') { break }
            } catch {
                if ((Get-Date) -ge $limite) { throw }
            }
            if ((Get-Date) -ge $limite) { throw "El puerto $puerto no está listo." }
            Start-Sleep -Seconds 1
        }
    }
}

function HuellasBases {
    $huellas = @{}
    foreach ($servicio in 'users', 'auth', 'orders', 'products') {
        $archivo = "${servicio}.db"
        $archivos = @(Compose exec -T $servicio ls -1 /data)
        if ($archivos.Count -ne 1 -or $archivos[0] -ne $archivo) {
            throw "La carpeta de datos de $servicio debe contener solo $archivo."
        }
        $huellas[$servicio] = [string](Compose exec -T $servicio sha256sum "/data/$archivo")
    }
    return $huellas
}

Push-Location $PSScriptRoot
try {
    Compose up --build -d
    EsperarServicios
    Compose ps
    $correo = "prueba-$([Guid]::NewGuid().ToString('N'))@ejemplo.com"

    $usuario = Solicitar 8000 '/usuarios' POST @{ nombre = 'Ana'; correo = $correo; clave = 'Prueba1234' } 201
    $producto = Solicitar 8003 '/productos' POST @{ nombre = 'Cuaderno'; precio = 2.5; stock = 20 } 201
    $pedido = Solicitar 8002 '/pedidos' POST @{ usuario_id = $usuario.id; producto_id = $producto.id; cantidad = 2 } 201
    $rutaUsuario = "/usuarios/$($usuario.id)"
    $rutaProducto = "/productos/$($producto.id)"
    $rutaPedido = "/pedidos/$($pedido.id)"

    $null = Solicitar 8000 $rutaUsuario PUT @{ nombre = 'Ana Pérez'; correo = $correo; clave = 'Prueba1234' }
    $null = Solicitar 8003 $rutaProducto PUT @{ nombre = 'Cuaderno'; precio = 3; stock = 18 }
    $null = Solicitar 8002 $rutaPedido PATCH @{ estado = 'enviado' }

    $authAntes = (HuellasBases).auth
    $correoAuth = $env:AUTH_EMAIL ? $env:AUTH_EMAIL : 'prueba@ejemplo.com'
    $claveAuth = $env:AUTH_PASSWORD ? $env:AUTH_PASSWORD : 'ClaveDemo-123'
    $login = Solicitar 8001 '/login' POST @{ correo = $correoAuth; clave = $claveAuth }
    $rechazado = Solicitar 8001 '/login' POST @{ correo = $correoAuth; clave = [Guid]::NewGuid().ToString() } 401
    if ($login.valido -ne $true -or $rechazado.valido -ne $false) { throw 'Respuesta de login incorrecta.' }

    $antes = HuellasBases
    if ($antes.auth -eq $authAntes) { throw 'Auth no guardó los intentos de login.' }
    Compose down
    Compose up -d
    EsperarServicios
    $despues = HuellasBases
    foreach ($servicio in $antes.Keys) {
        if ($antes[$servicio] -ne $despues[$servicio]) { throw "Cambió la base de $servicio al recrear el contenedor." }
    }

    if ((Solicitar 8000 $rutaUsuario).nombre -ne 'Ana Pérez' -or
        (Solicitar 8003 $rutaProducto).stock -ne 18 -or
        (Solicitar 8002 $rutaPedido).estado -ne 'enviado') {
        throw 'Los cambios deberían persistir tras recrear los contenedores.'
    }
    if ((Solicitar 8000 '/usuarios').id -notcontains $usuario.id -or
        (Solicitar 8003 '/productos').id -notcontains $producto.id -or
        (Solicitar 8002 '/pedidos').id -notcontains $pedido.id) {
        throw 'Faltan registros en las listas.'
    }

    Solicitar 8002 $rutaPedido DELETE $null 204
    Solicitar 8003 $rutaProducto DELETE $null 204
    Solicitar 8000 $rutaUsuario DELETE $null 204
    $null = Solicitar 8002 $rutaPedido GET $null 404
    $null = Solicitar 8003 $rutaProducto GET $null 404
    $null = Solicitar 8000 $rutaUsuario GET $null 404

    Compose ps
    Compose logs --tail 15
    Write-Host 'CRUD, login y persistencia verificados.'
} finally {
    try { Compose down } finally { Pop-Location }
}
