import boto3
from botocore.exceptions import ClientError
from fastapi import HTTPException

class UsuariosDynamo:
    def __init__(self, tabla):
        self.tabla = boto3.resource("dynamodb").Table(tabla)
        self.cliente = self.tabla.meta.client

    def salud(self):
        self.tabla.get_item(Key={"pk": "contador"})

    def buscar(self, usuario_id):
        usuario = self.tabla.get_item(
            Key={"pk": f"usuario#{usuario_id}"}, ConsistentRead=True
        ).get("Item")
        if usuario is None:
            raise HTTPException(404, "Usuario no encontrado")
        return usuario

    @staticmethod
    def publico(usuario):
        return {"id": int(usuario["id"]), "nombre": usuario["nombre"], "correo": usuario["correo"]}

    def listar(self):
        opciones = {"FilterExpression": "begins_with(pk, :prefijo)",
                    "ExpressionAttributeValues": {":prefijo": "usuario#"},
                    "ConsistentRead": True}
        usuarios = []
        while True:
            pagina = self.tabla.scan(**opciones)
            usuarios.extend(self.publico(usuario) for usuario in pagina["Items"])
            if "LastEvaluatedKey" not in pagina:
                return sorted(usuarios, key=lambda usuario: usuario["id"])
            opciones["ExclusiveStartKey"] = pagina["LastEvaluatedKey"]

    def ejecutar(self, *acciones):
        # El recurso Boto3 convierte los tipos de Python al formato DynamoDB.
        self.cliente.transact_write_items(TransactItems=[
            {operacion: {"TableName": self.tabla.name, **datos}}
            for operacion, datos in acciones
        ])

    def guardar(self, nombre, correo, clave_hash, anterior=None):
        if anterior is None:
            numero = self.tabla.update_item(
                Key={"pk": "contador"}, UpdateExpression="ADD ultimo :uno",
                ExpressionAttributeValues={":uno": 1}, ReturnValues="UPDATED_NEW"
            )
            anterior = {"id": numero["Attributes"]["ultimo"]}
        usuario_id = anterior["id"]
        correo_anterior = anterior.get("correo")
        usuario = {"pk": f"usuario#{usuario_id}", "id": usuario_id, "nombre": nombre,
                   "correo": correo, "clave_hash": clave_hash}
        acciones = []
        if correo != correo_anterior:
            acciones.append(("Put", {"Item": {"pk": f"correo#{correo}"},
                                     "ConditionExpression": "attribute_not_exists(pk)"}))
        escritura = {"Item": usuario, "ConditionExpression": "attribute_not_exists(pk)"}
        if correo_anterior is not None:
            escritura.update(ConditionExpression="correo = :anterior",
                             ExpressionAttributeValues={":anterior": correo_anterior})
            if correo_anterior != correo:
                acciones.append(("Delete", {"Key": {"pk": f"correo#{correo_anterior}"}}))
        acciones.append(("Put", escritura))
        try:
            self.ejecutar(*acciones)
        except ClientError as error:
            if error.response["Error"]["Code"] == "TransactionCanceledException":
                razones = error.response.get("CancellationReasons", [])
                if any(razon.get("Code") in {"ConditionalCheckFailed", "TransactionConflict"} for razon in razones):
                    raise HTTPException(409, "El correo ya está registrado o el usuario cambió") from error
            raise
        return self.publico(usuario)

    def eliminar(self, usuario_id):
        usuario = self.buscar(usuario_id)
        try:
            self.ejecutar(
                ("Delete", {"Key": {"pk": usuario["pk"]}, "ConditionExpression": "correo = :correo",
                            "ExpressionAttributeValues": {":correo": usuario["correo"]}}),
                ("Delete", {"Key": {"pk": f'correo#{usuario["correo"]}'}}),
            )
        except ClientError as error:
            if error.response["Error"]["Code"] == "TransactionCanceledException" and any(
                razon.get("Code") in {"ConditionalCheckFailed", "TransactionConflict"}
                for razon in error.response.get("CancellationReasons", [])
            ):
                raise HTTPException(409, "El usuario cambió durante la solicitud") from error
            raise
