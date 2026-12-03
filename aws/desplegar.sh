#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export AWS_REGION="${AWS_REGION:-us-east-2}" AWS_PAGER=""
export AWS_DEFAULT_REGION="$AWS_REGION"
pila="${PILA:-microservicios-demo}"
version="${VERSION_IMAGEN:-$(git rev-parse --short HEAD)}"
ip_equipo="${1:?Indica la IPv4 pública de tu equipo}"
ip_pruebas="$(curl -fsS https://checkip.amazonaws.com)"
[[ "$ip_equipo" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]
[[ "$ip_pruebas" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]
cidr_pruebas=""
if [[ "$ip_equipo" != "$ip_pruebas" ]]; then cidr_pruebas="$ip_pruebas/32"; fi

vpc="$(aws ec2 describe-vpcs --filters Name=is-default,Values=true --query 'Vpcs[0].VpcId' --output text)"
[[ "$vpc" == vpc-* ]] || { echo 'Hace falta la VPC predeterminada.' >&2; exit 1; }
subredes="$(aws ec2 describe-subnets --filters "Name=vpc-id,Values=$vpc" Name=default-for-az,Values=true \
    --query 'join(`,`, Subnets[].SubnetId)' --output text)"
[[ "$subredes" == subnet-* ]] || { echo 'No se encontraron subredes predeterminadas.' >&2; exit 1; }

aplicar() {
    aws cloudformation deploy --stack-name "$pila" --template-file aws/infra.json --capabilities CAPABILITY_IAM \
        --no-fail-on-empty-changeset --parameter-overrides "VpcId=$vpc" "Subnets=$subredes" \
        "DemoCidr=$ip_equipo/32" "PruebasCidr=$cidr_pruebas" "ActivarServicios=$1" "VersionImagen=$version"
}
aws cloudformation validate-template --template-body file://aws/infra.json >/dev/null
estado="$(aws cloudformation describe-stacks --stack-name "$pila" \
    --query 'Stacks[0].Parameters[?ParameterKey==`ActivarServicios`].ParameterValue | [0]' --output text 2>&1)" || {
    if [[ "$estado" != *"does not exist"* ]]; then echo "$estado" >&2; exit 1; fi
    aplicar no
}

cuenta="$(aws sts get-caller-identity --query Account --output text)"
registro="$cuenta.dkr.ecr.$AWS_REGION.amazonaws.com"
aws ecr get-login-password | docker login --username AWS --password-stdin "$registro"
trap 'docker logout "$registro" >/dev/null || true' EXIT
for servicio in users auth orders products; do
    repo="$pila/$servicio"
    imagen="$registro/$repo:$version"
    if aws ecr describe-images --repository-name "$repo" --image-ids "imageTag=$version" >/dev/null 2>&1; then
        echo "ECR ya tiene $repo:$version"
    else
        docker build --platform linux/amd64 -t "$imagen" "$servicio"
        docker push "$imagen"
    fi
    aws ecr describe-images --repository-name "$repo" --image-ids "imageTag=$version" \
        --query 'imageDetails[0].[imageDigest,imagePushedAt]' --output table
done

aplicar si
aws ecs describe-services --cluster "$pila" --services users auth orders products \
    --query 'services[].[serviceName,launchType,runningCount,desiredCount]' --output table
bash aws/endpoints.sh
