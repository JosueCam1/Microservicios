#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export AWS_REGION="${AWS_REGION:-us-east-2}" AWS_PAGER=""
export AWS_DEFAULT_REGION="$AWS_REGION"
pila="${PILA:-microservicios-demo}"

json() {
    curl -fsS --max-time 15 -H 'Content-Type: application/json' "$@"
}

conectar() {
    local endpoints servicio url
    endpoints="$(bash aws/endpoints.sh)"
    while read -r servicio url; do
        case "$servicio" in
            users) users="$url" ;;
            auth) auth="$url" ;;
            orders) orders="$url" ;;
            products) products="$url" ;;
        esac
        json "$url/health" | jq -e '.estado == "ok"' >/dev/null
    done <<< "$endpoints"
    printf '%s\n' "$endpoints"
}

conectar
correo="demo-$(date +%s)-$RANDOM@ejemplo.com"
usuario="$(json -X POST "$users/usuarios" -d "$(jq -nc --arg correo "$correo" \
    '{correo:$correo,nombre:"Ana",clave:"DemoLocal-12345"}')" | jq -er '.id')"
producto="$(json -X POST "$products/productos" -d '{"nombre":"Cuaderno","precio":2.5,"stock":20}' | jq -er '.id')"
pedido="$(json -X POST "$orders/pedidos" -d "$(jq -nc --argjson u "$usuario" --argjson p "$producto" \
    '{usuario_id:$u,producto_id:$p,cantidad:2}')" | jq -er '.id')"

json -X PUT "$users/usuarios/$usuario" -d "$(jq -nc --arg correo "$correo" \
    '{correo:$correo,nombre:"Ana Perez",clave:"DemoLocal-12345"}')" | jq -e '.nombre == "Ana Perez"'
json -X PUT "$products/productos/$producto" -d '{"nombre":"Cuaderno","precio":3,"stock":18}' | jq -e '.stock == 18'
json -X PATCH "$orders/pedidos/$pedido" -d '{"estado":"enviado"}' | jq -e '.estado == "enviado"'

secreto="$(aws cloudformation describe-stacks --stack-name "$pila" \
    --query 'Stacks[0].Outputs[?OutputKey==`ClaveAuth`].OutputValue | [0]' --output text)"
aws secretsmanager get-secret-value --secret-id "$secreto" --query SecretString --output text |
    jq -Rnc '{correo:"demo@ejemplo.com", clave:input}' |
    json -X POST "$auth/login" -d @- | jq -e '.valido == true'
invalido="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 15 -H 'Content-Type: application/json' \
    -d '{"correo":"demo@ejemplo.com","clave":"incorrecta"}' "$auth/login")"
[[ "$invalido" == 401 ]]

echo 'Registros de las cuatro tablas AWS'
for servicio in users auth orders products; do
    aws dynamodb scan --table-name "$pila-$servicio" --select COUNT --consistent-read \
        --query '{Cantidad:Count}' --output table
done

echo 'Reemplazando las cuatro tareas de demostración'
for servicio in users auth orders products; do
    aws ecs update-service --cluster "$pila" --service "$servicio" --force-new-deployment \
        --query 'service.serviceName' --output text
done
aws ecs wait services-stable --cluster "$pila" --services users auth orders products
conectar

json "$users/usuarios/$usuario" | jq -e '.nombre == "Ana Perez"'
json "$products/productos/$producto" | jq -e '.stock == 18'
json "$orders/pedidos/$pedido" | jq -e '.estado == "enviado"'
json "$users/usuarios" | jq -e --argjson id "$usuario" 'any(.[]; .id == $id)'
json "$products/productos" | jq -e --argjson id "$producto" 'any(.[]; .id == $id)'
json "$orders/pedidos" | jq -e --argjson id "$pedido" 'any(.[]; .id == $id)'
for servicio in users auth orders products; do
    aws logs tail "/ecs/$pila/$servicio" --since 30m --format short
done

if [[ "${BORRAR_REGISTROS_DEMO:-no}" == "si" ]]; then
    json -X DELETE "$orders/pedidos/$pedido"
    json -X DELETE "$products/productos/$producto"
    json -X DELETE "$users/usuarios/$usuario"
fi
echo 'CRUD, login, persistencia y CloudWatch comprobados.'
