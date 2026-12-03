# Cuatro microservicios con SQLite

| API | Lenguaje | Puerto local | Archivo SQLite | Volumen |
| --- | --- | --- | --- | --- |
| Users | Python con FastAPI | 8000 | users.db | users_data |
| Auth | Java | 8001 | auth.db | auth_data |
| Orders | Go | 8002 | orders.db | orders_data |
| Products | JavaScript con Express | 8003 | products.db | products_data |

Cada contenedor crea sus tablas al arrancar y guarda su base en su propio volumen en `/data`. Las APIs funcionan de forma independiente. Los IDs de usuario y producto en un pedido son referencias informativas. La cuenta de demostración de Auth se configura por separado de Users.

## Principios de la arquitectura

| Principio de la imagen | Cómo se aplica |
| --- | --- |
| Descentralizado | Cada servicio administra sus tablas y su volumen de SQLite. |
| Políglota | Users usa Python, Auth usa Java, Orders usa Go y Products usa JavaScript. |
| Independiente | Los servicios arrancan por separado y cada uno publica su propio puerto. |
| Una responsabilidad | Users gestiona usuarios, Auth valida credenciales, Orders gestiona pedidos y Products gestiona productos. |
| Caja negra | El cliente usa rutas HTTP y objetos JSON. Las consultas SQL y los archivos SQLite quedan dentro de cada servicio. |
| Quien lo construye lo opera | Cada servicio trae su Dockerfile, una ruta de salud y comandos para consultar su estado y sus logs. |

Por ejemplo, puedes construir, ejecutar, comprobar y detener solamente Orders:

```powershell
docker compose up --build -d orders
Invoke-RestMethod http://localhost:8002/health
docker compose ps orders
docker compose logs orders
docker compose stop orders
```

## Ejecutar

Abre Docker Desktop en modo de contenedores Linux. Desde la carpeta que contiene `docker-compose.yml`, ejecuta:

```powershell
docker compose up --build -d
docker compose ps
docker compose logs --tail 20
```

Cada API tiene un `GET /health` que comprueba el acceso a SQLite. FastAPI también ofrece [Swagger UI](http://localhost:8000/docs) para probar Users desde el navegador.

## Endpoints

Usa `http://localhost:PUERTO` seguido de la ruta. Envía los cuerpos con UTF-8 y `Content-Type: application/json`.

| Puerto | Método y ruta | Resultado o cuerpo esperado |
| --- | --- | --- |
| 8000 | POST /usuarios | Crea un usuario con `nombre`, `correo` y `clave` de 8 caracteres o más |
| 8000 | GET /usuarios | Lista los usuarios |
| 8000 | GET /usuarios/{id} | Consulta un usuario |
| 8000 | PUT /usuarios/{id} | Reemplaza nombre, correo y clave |
| 8000 | DELETE /usuarios/{id} | Elimina un usuario |
| 8001 | POST /login | Recibe `correo` y `clave`; devuelve `valido` y un mensaje |
| 8002 | POST /pedidos | Recibe `usuario_id`, `producto_id` y `cantidad` como enteros positivos |
| 8002 | GET /pedidos | Lista los pedidos |
| 8002 | GET /pedidos/{id} | Consulta un pedido |
| 8002 | PATCH /pedidos/{id} | Recibe `estado` con valor pendiente, enviado, entregado o cancelado |
| 8002 | DELETE /pedidos/{id} | Elimina un pedido |
| 8003 | POST /productos | Recibe `nombre`, `precio`, `stock` y `descripcion` opcional |
| 8003 | GET /productos | Lista los productos |
| 8003 | GET /productos/{id} | Consulta un producto |
| 8003 | PUT /productos/{id} | Reemplaza los datos del producto |
| 8003 | DELETE /productos/{id} | Elimina un producto |

Las creaciones devuelven HTTP 201 y las eliminaciones exitosas devuelven 204 sin cuerpo. Auth devuelve HTTP 200 para credenciales válidas y 401 para inválidas. Guarda el resultado y la fecha de cada intento con datos válidos para el formulario. Users y Auth guardan la clave como un hash con sal.

## Probar desde PowerShell

```powershell
$usuario = Invoke-RestMethod 'http://localhost:8000/usuarios' -Method Post -ContentType 'application/json' -Body '{"nombre":"Ana","correo":"ana@ejemplo.com","clave":"MiClave123"}'
$producto = Invoke-RestMethod 'http://localhost:8003/productos' -Method Post -ContentType 'application/json' -Body '{"nombre":"Cuaderno","precio":2.5,"descripcion":"80 hojas","stock":20}'
$pedido = Invoke-RestMethod 'http://localhost:8002/pedidos' -Method Post -ContentType 'application/json' -Body (@{usuario_id=$usuario.id; producto_id=$producto.id; cantidad=2} | ConvertTo-Json)
Invoke-RestMethod "http://localhost:8002/pedidos/$($pedido.id)" -Method Patch -ContentType 'application/json' -Body '{"estado":"enviado"}'
Invoke-RestMethod 'http://localhost:8001/login' -Method Post -ContentType 'application/json' -Body '{"correo":"demo@ejemplo.com","clave":"Demo-12345"}'
```

La cuenta de Auth es de demostración. Puedes cambiarla en un archivo `.env` junto al Compose con `AUTH_EMAIL` y `AUTH_PASSWORD`. Ejecuta `docker compose up -d` para aplicar cambios.

## Demostración y persistencia

Ejecuta `pwsh -File .\demostracion.ps1` con PowerShell 7. Usa un proyecto de Compose separado, con otros volúmenes, y requiere que los puertos 8000–8003 estén libres. Si ya levantaste el proyecto principal, ejecuta primero `docker compose down`.

El guion comprueba las cuatro APIs, realiza los CRUD, verifica ambos resultados de login, inspecciona qué archivo de base existe en cada contenedor y compara su contenido tras recrearlos. Muestra el estado y los logs. Deja los contenedores de prueba detenidos y conserva sus volúmenes.

Para comprobar la persistencia manualmente, crea un registro y ejecuta:

```powershell
docker compose down
docker compose up -d
Invoke-RestMethod 'http://localhost:8002/pedidos'
```

`docker compose down` conserva los volúmenes. La opción `-v` los elimina junto con los datos.


## Ejecutar en AWS

En local, cada API usa SQLite como antes. En Fargate, `DYNAMODB_TABLE` selecciona su tabla de DynamoDB. Cada tarea tiene un rol IAM limitado a esa tabla. La contraseña de demostración de Auth se genera en Secrets Manager y ECS la entrega al contenedor al arrancar.

Abre AWS CloudShell en Ohio (`us-east-2`). Clona esta rama del proyecto y ejecuta desde el repositorio:

~~~bash
bash aws/desplegar.sh TU_IP_PUBLICA
~~~

El comando crea cuatro repositorios privados de ECR y las tablas. Después construye y sube las imágenes, inicia los cuatro servicios Fargate y muestra sus direcciones. Los servicios tienen una IP por tarea. El grupo de seguridad permite los puertos 8000 a 8003 desde tu IP y la IP de CloudShell. Puedes consultar las direcciones actuales con `bash aws/endpoints.sh`.

### Demostrar el funcionamiento

~~~bash
bash aws/probar.sh
~~~

Graba la ejecución local de Docker Compose y luego el inventario de ECR, ECS, DynamoDB y CloudWatch en la consola. El script realiza las solicitudes y vuelve a consultar los datos una vez que ECS reemplaza las tareas. Usa `BORRAR_REGISTROS_DEMO=si bash aws/probar.sh` si quieres ejecutar también los DELETE al final de la prueba. Usa únicamente datos ficticios durante esta demostración por HTTP. La clave de Auth se pasa entre comandos sin imprimirla.

### Retirar la infraestructura de la actividad

Cuando termines de grabar y conservar la evidencia necesaria, borra la pila de la demostración. Esto elimina los cuatro servicios, sus tablas y sus imágenes. Comprueba el nombre y la región antes de ejecutar:

~~~bash
aws cloudformation delete-stack --stack-name microservicios-demo --region us-east-2
aws cloudformation wait stack-delete-complete --stack-name microservicios-demo --region us-east-2
~~~
