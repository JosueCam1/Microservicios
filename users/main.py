import os
import sqlite3
from contextlib import contextmanager
from hashlib import scrypt
from pathlib import Path
from secrets import token_bytes

from fastapi import FastAPI, HTTPException, Response
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from pydantic import BaseModel, ConfigDict, Field, field_validator

from dynamo import UsuariosDynamo


tabla_aws = os.getenv('DYNAMODB_TABLE')
usuarios_aws = UsuariosDynamo(tabla_aws) if tabla_aws else None
ruta_base = Path(os.getenv("DB_PATH", "users.db"))
app = FastAPI(title="Users API")


@app.exception_handler(RequestValidationError)
async def error_validacion(_solicitud, error):
    detalles = [{"loc": dato["loc"], "msg": dato["msg"], "type": dato["type"]}
                for dato in error.errors()]
    return JSONResponse(status_code=422, content={"detail": detalles})


@contextmanager
def conectar():
    ruta_base.parent.mkdir(parents=True, exist_ok=True)
    conexion = sqlite3.connect(ruta_base)
    conexion.row_factory = sqlite3.Row
    try:
        with conexion:
            yield conexion
    finally:
        conexion.close()


if usuarios_aws is None:
    with conectar() as conexion:
        conexion.execute("""
            CREATE TABLE IF NOT EXISTS usuarios (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                nombre TEXT NOT NULL,
                correo TEXT NOT NULL UNIQUE,
                clave_hash TEXT NOT NULL
            )
        """)


class DatosUsuario(BaseModel):
    model_config = ConfigDict(extra="forbid")
    nombre: str = Field(min_length=1, max_length=120)
    correo: str = Field(pattern=r"^[^\s@]+@[^\s@]+\.[^\s@]+$", max_length=254)
    clave: str = Field(min_length=8, max_length=128)

    @field_validator("nombre", "correo", mode="before")
    @classmethod
    def quitar_espacios(cls, valor):
        return valor.strip() if isinstance(valor, str) else valor


def proteger_clave(clave: str) -> str:
    sal = token_bytes(16)
    resumen = scrypt(clave.encode(), salt=sal, n=16384, r=8, p=1)
    return f"{sal.hex()}:{resumen.hex()}"


def buscar_usuario(conexion, usuario_id):
    usuario = conexion.execute(
        "SELECT id, nombre, correo FROM usuarios WHERE id = ?", (usuario_id,)
    ).fetchone()
    if usuario is None:
        raise HTTPException(404, "Usuario no encontrado")
    return dict(usuario)


@app.get("/health")
def estado():
    if usuarios_aws:
        usuarios_aws.salud()
        return {"estado": "ok"}
    with conectar() as conexion:
        conexion.execute("SELECT 1 FROM usuarios LIMIT 1").fetchone()
    return {"estado": "ok"}


@app.post("/usuarios", status_code=201)
def registrar(datos: DatosUsuario):
    if usuarios_aws:
        return usuarios_aws.guardar(datos.nombre, datos.correo.lower(), proteger_clave(datos.clave))
    try:
        with conectar() as conexion:
            resultado = conexion.execute(
                "INSERT INTO usuarios (nombre, correo, clave_hash) VALUES (?, ?, ?)",
                (datos.nombre, datos.correo.lower(), proteger_clave(datos.clave)),
            )
            return buscar_usuario(conexion, resultado.lastrowid)
    except sqlite3.IntegrityError:
        raise HTTPException(409, "El correo ya está registrado")


@app.get("/usuarios")
def listar():
    if usuarios_aws:
        return usuarios_aws.listar()
    with conectar() as conexion:
        return [dict(usuario) for usuario in conexion.execute(
            "SELECT id, nombre, correo FROM usuarios ORDER BY id"
        )]


@app.get("/usuarios/{usuario_id}")
def consultar(usuario_id: int):
    if usuarios_aws:
        return usuarios_aws.publico(usuarios_aws.buscar(usuario_id))
    with conectar() as conexion:
        return buscar_usuario(conexion, usuario_id)


@app.put("/usuarios/{usuario_id}")
def actualizar(usuario_id: int, datos: DatosUsuario):
    if usuarios_aws:
        anterior = usuarios_aws.buscar(usuario_id)
        return usuarios_aws.guardar(datos.nombre, datos.correo.lower(), proteger_clave(datos.clave), anterior)
    try:
        with conectar() as conexion:
            resultado = conexion.execute(
                "UPDATE usuarios SET nombre = ?, correo = ?, clave_hash = ? WHERE id = ?",
                (datos.nombre, datos.correo.lower(), proteger_clave(datos.clave), usuario_id),
            )
            if resultado.rowcount == 0:
                raise HTTPException(404, "Usuario no encontrado")
            return buscar_usuario(conexion, usuario_id)
    except sqlite3.IntegrityError:
        raise HTTPException(409, "El correo ya está registrado")


@app.delete("/usuarios/{usuario_id}", status_code=204)
def eliminar(usuario_id: int):
    if usuarios_aws:
        usuarios_aws.eliminar(usuario_id)
        return Response(status_code=204)
    with conectar() as conexion:
        resultado = conexion.execute("DELETE FROM usuarios WHERE id = ?", (usuario_id,))
        if resultado.rowcount == 0:
            raise HTTPException(404, "Usuario no encontrado")
    return Response(status_code=204)
