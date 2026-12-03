package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type pedidosDynamo struct {
	cliente *dynamodb.Client
	tabla   *string
}

func clavePedido(id int64) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: fmt.Sprintf("pedido#%d", id)}}
}

func (base pedidosDynamo) leer(ctx context.Context, clave map[string]types.AttributeValue) (map[string]types.AttributeValue, error) {
	resultado, err := base.cliente.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: base.tabla, Key: clave, ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	return resultado.Item, nil
}

func (base pedidosDynamo) listar(ctx context.Context) ([]Pedido, error) {
	paginas := dynamodb.NewScanPaginator(base.cliente, &dynamodb.ScanInput{
		TableName: base.tabla, ConsistentRead: aws.Bool(true),
		FilterExpression:          aws.String("begins_with(pk, :prefijo)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":prefijo": &types.AttributeValueMemberS{Value: "pedido#"}},
	})
	pedidos := []Pedido{}
	for paginas.HasMorePages() {
		pagina, err := paginas.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		var lote []Pedido
		if err := attributevalue.UnmarshalListOfMaps(pagina.Items, &lote); err != nil {
			return nil, err
		}
		pedidos = append(pedidos, lote...)
	}
	sort.Slice(pedidos, func(i, j int) bool { return pedidos[i].ID < pedidos[j].ID })
	return pedidos, nil
}

func (base pedidosDynamo) crear(ctx context.Context, pedido Pedido) (Pedido, error) {
	contador, err := base.cliente.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: base.tabla, Key: map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "contador"}},
		UpdateExpression:          aws.String("ADD ultimo :uno"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":uno": &types.AttributeValueMemberN{Value: "1"}},
		ReturnValues:              types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return pedido, err
	}
	valor, ok := contador.Attributes["ultimo"].(*types.AttributeValueMemberN)
	if !ok {
		return pedido, errors.New("DynamoDB devolvió un contador inválido")
	}
	pedido.ID, err = strconv.ParseInt(valor.Value, 10, 64)
	if err != nil {
		return pedido, err
	}
	item, err := attributevalue.MarshalMap(pedido)
	if err != nil {
		return pedido, err
	}
	item["pk"] = clavePedido(pedido.ID)["pk"]
	_, err = base.cliente.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: base.tabla, Item: item, ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	return pedido, err
}

func (base pedidosDynamo) actualizar(ctx context.Context, id int64, estado string) (Pedido, error) {
	resultado, err := base.cliente.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: base.tabla, Key: clavePedido(id), ConditionExpression: aws.String("attribute_exists(pk)"),
		UpdateExpression:          aws.String("SET Estado = :estado"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":estado": &types.AttributeValueMemberS{Value: estado}},
		ReturnValues:              types.ReturnValueAllNew,
	})
	var pedido Pedido
	var falta *types.ConditionalCheckFailedException
	if errors.As(err, &falta) {
		return pedido, sql.ErrNoRows
	}
	if err != nil {
		return pedido, err
	}
	err = attributevalue.UnmarshalMap(resultado.Attributes, &pedido)
	return pedido, err
}
