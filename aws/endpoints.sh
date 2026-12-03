#!/usr/bin/env bash
set -euo pipefail
export AWS_REGION="${AWS_REGION:-us-east-2}" AWS_PAGER=""
export AWS_DEFAULT_REGION="$AWS_REGION"
pila="${PILA:-microservicios-demo}"
servicios=(users auth orders products)

for idx in "${!servicios[@]}"; do
    servicio="${servicios[$idx]}"
    tarea="$(aws ecs list-tasks --cluster "$pila" --service-name "$servicio" --desired-status RUNNING \
        --query 'taskArns[0]' --output text)"
    [[ "$tarea" == arn:* ]] || { echo "Sin tareas para $servicio" >&2; exit 1; }
    interfaz="$(aws ecs describe-tasks --cluster "$pila" --tasks "$tarea" \
        --query 'tasks[0].attachments[].details[] | [?name==`networkInterfaceId`].value | [0]' --output text)"
    [[ "$interfaz" == eni-* ]] || { echo "Sin interfaz para $servicio" >&2; exit 1; }
    ip="$(aws ec2 describe-network-interfaces --network-interface-ids "$interfaz" \
        --query 'NetworkInterfaces[0].Association.PublicIp' --output text)"
    [[ "$ip" != None ]] || { echo "Sin IP para $servicio" >&2; exit 1; }
    printf '%s http://%s:%s\n' "$servicio" "$ip" "$((8000 + idx))"
done
