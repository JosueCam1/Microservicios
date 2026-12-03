const { DynamoDBClient } = require('@aws-sdk/client-dynamodb');
const { DynamoDBDocumentClient, GetCommand, ScanCommand, PutCommand, DeleteCommand, UpdateCommand } = require('@aws-sdk/lib-dynamodb');

function productosDynamo(tabla) {
  const cliente = DynamoDBDocumentClient.from(new DynamoDBClient({}));
  const enviar = (Comando, datos) => cliente.send(new Comando({ TableName: tabla, ...datos }));
  const clave = (id) => ({ pk: `producto#${id}` });

  function publico(item) {
    if (!item) return undefined;
    const { id, nombre, precio, descripcion, stock } = item;
    return { id, nombre, precio, descripcion, stock };
  }

  return {
    salud: () => enviar(GetCommand, { Key: { pk: 'contador' } }),
    async buscar(id) {
      return publico((await enviar(GetCommand, { Key: clave(id), ConsistentRead: true })).Item);
    },
    async listar() {
      const productos = [];
      let siguiente;
      do {
        const pagina = await enviar(ScanCommand, {
          FilterExpression: 'begins_with(pk, :prefijo)',
          ExpressionAttributeValues: { ':prefijo': 'producto#' },
          ExclusiveStartKey: siguiente,
          ConsistentRead: true,
        });
        productos.push(...pagina.Items.map(publico));
        siguiente = pagina.LastEvaluatedKey;
      } while (siguiente);
      return productos.sort((a, b) => a.id - b.id);
    },
    async crear(producto) {
      const contador = await enviar(UpdateCommand, {
        Key: { pk: 'contador' }, UpdateExpression: 'ADD ultimo :uno',
        ExpressionAttributeValues: { ':uno': 1 }, ReturnValues: 'UPDATED_NEW',
      });
      return this.actualizar(contador.Attributes.ultimo, producto, true);
    },
    async actualizar(id, [nombre, precio, descripcion, stock], nuevo = false) {
      const item = { ...clave(id), id, nombre, precio, descripcion, stock };
      try {
        await enviar(PutCommand, { Item: item,
          ConditionExpression: nuevo ? 'attribute_not_exists(pk)' : 'attribute_exists(pk)' });
        return publico(item);
      } catch (error) {
        if (!nuevo && error.name === 'ConditionalCheckFailedException') return undefined;
        throw error;
      }
    },
    async eliminar(id) {
      const resultado = await enviar(DeleteCommand, { Key: clave(id), ReturnValues: 'ALL_OLD' });
      return !!resultado.Attributes;
    },
  };
}

module.exports = productosDynamo;
