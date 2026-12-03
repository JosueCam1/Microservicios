package main

import (
	"context"

	"database/sql"
	"encoding/json"
	"errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Pedido struct {
	ID         int64  `json:"id"`
	UsuarioID  int64  `json:"usuario_id"`
	ProductoID int64  `json:"producto_id"`
	Cantidad   int    `json:"cantidad"`
	Estado     string `json:"estado"`
	Fecha      string `json:"fecha"`
}

type DatosPedido struct {
	UsuarioID  int64 `json:"usuario_id"`
	ProductoID int64 `json:"producto_id"`
	Cantidad   int   `json:"cantidad"`
}

type API struct {
	base *sql.DB
	aws  *pedidosDynamo
}

const campos = "id, usuario_id, producto_id, cantidad, estado, fecha"

func main() {
	api := API{}
	if tabla := os.Getenv("DYNAMODB_TABLE"); tabla != "" {
		configuracion, err := config.LoadDefaultConfig(context.Background())
		if err != nil {
			log.Fatal(err)
		}
		api.aws = &pedidosDynamo{cliente: dynamodb.NewFromConfig(configuracion), tabla: aws.String(tabla)}
	} else {
		api.base = abrirSQLite()
		defer api.base.Close()
	}

	servir(api)
}

func abrirSQLite() *sql.DB {
	rutaBase := os.Getenv("DB_PATH")
	if rutaBase == "" {
		rutaBase = "orders.db"
	}
	if err := os.MkdirAll(filepath.Dir(rutaBase), 0755); err != nil {
		log.Fatal(err)
	}
	base, err := sql.Open("sqlite", rutaBase)
	if err != nil {
		log.Fatal(err)
	}
	base.SetMaxOpenConns(1)
	if _, err := base.Exec(`
        CREATE TABLE IF NOT EXISTS pedidos (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            usuario_id INTEGER NOT NULL CHECK (usuario_id > 0),
            producto_id INTEGER NOT NULL CHECK (producto_id > 0),
            cantidad INTEGER NOT NULL CHECK (cantidad > 0),
            estado TEXT NOT NULL CHECK (estado IN ('pendiente','enviado','entregado','cancelado')),
            fecha TEXT NOT NULL
        )
    `); err != nil {
		log.Fatal(err)
	}

	return base
}

func servir(api API) {
	rutas := http.NewServeMux()
	rutas.HandleFunc("GET /health", api.salud)
	rutas.HandleFunc("GET /pedidos", api.listar)
	rutas.HandleFunc("POST /pedidos", api.crear)
	rutas.HandleFunc("GET /pedidos/{id}", api.pedidoPorID)
	rutas.HandleFunc("PATCH /pedidos/{id}", api.pedidoPorID)
	rutas.HandleFunc("DELETE /pedidos/{id}", api.pedidoPorID)
	rutas.HandleFunc("/", func(respuesta http.ResponseWriter, solicitud *http.Request) {
		fallo(respuesta, 404, "Ruta o método no disponible")
	})

	servidor := http.Server{
		Addr:              ":8002",
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		Handler:           rutas,
	}
	log.Println("Orders API en el puerto 8002")
	log.Fatal(servidor.ListenAndServe())
}

func jsonRespuesta(respuesta http.ResponseWriter, codigo int, datos any) {
	respuesta.Header().Set("Content-Type", "application/json; charset=utf-8")
	respuesta.WriteHeader(codigo)
	if err := json.NewEncoder(respuesta).Encode(datos); err != nil {
		log.Println(err)
	}
}

func fallo(respuesta http.ResponseWriter, codigo int, mensaje string) {
	jsonRespuesta(respuesta, codigo, map[string]string{"error": mensaje})
}

func errorBase(respuesta http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		fallo(respuesta, 404, "Pedido no encontrado")
		return
	}
	log.Println(err)
	fallo(respuesta, 500, "Error al consultar SQLite")
}

func leerJSON(respuesta http.ResponseWriter, solicitud *http.Request, destino any) bool {
	lector := json.NewDecoder(http.MaxBytesReader(respuesta, solicitud.Body, 16*1024))
	lector.DisallowUnknownFields()
	if lector.Decode(destino) != nil || lector.Decode(new(any)) != io.EOF {
		fallo(respuesta, 400, "JSON inválido")
		return false
	}
	return true
}

func escanear(fila interface{ Scan(...any) error }) (Pedido, error) {
	var pedido Pedido
	err := fila.Scan(&pedido.ID, &pedido.UsuarioID, &pedido.ProductoID, &pedido.Cantidad, &pedido.Estado, &pedido.Fecha)
	return pedido, err
}

func responderPedido(respuesta http.ResponseWriter, codigo int, fila *sql.Row) {
	pedido, err := escanear(fila)
	if err != nil {
		errorBase(respuesta, err)
		return
	}
	jsonRespuesta(respuesta, codigo, pedido)
}

func (api API) salud(respuesta http.ResponseWriter, solicitud *http.Request) {
	if api.aws != nil {
		_, err := api.aws.leer(solicitud.Context(), map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "contador"}})
		if err != nil {
			errorBase(respuesta, err)
			return
		}
		jsonRespuesta(respuesta, 200, map[string]string{"estado": "ok"})
		return
	}
	var total int
	if err := api.base.QueryRowContext(solicitud.Context(), "SELECT COUNT(*) FROM pedidos").Scan(&total); err != nil {
		errorBase(respuesta, err)
		return
	}
	jsonRespuesta(respuesta, 200, map[string]string{"estado": "ok"})
}

func (api API) listar(respuesta http.ResponseWriter, solicitud *http.Request) {
	if api.aws != nil {
		pedidos, err := api.aws.listar(solicitud.Context())
		if err != nil {
			errorBase(respuesta, err)
			return
		}
		jsonRespuesta(respuesta, 200, pedidos)
		return
	}
	filas, err := api.base.QueryContext(solicitud.Context(), "SELECT "+campos+" FROM pedidos ORDER BY id")
	if err != nil {
		errorBase(respuesta, err)
		return
	}
	defer filas.Close()
	pedidos := []Pedido{}
	for filas.Next() {
		pedido, err := escanear(filas)
		if err != nil {
			errorBase(respuesta, err)
			return
		}
		pedidos = append(pedidos, pedido)
	}
	if err := filas.Err(); err != nil {
		errorBase(respuesta, err)
		return
	}
	jsonRespuesta(respuesta, 200, pedidos)
}

func (api API) crear(respuesta http.ResponseWriter, solicitud *http.Request) {
	var datos DatosPedido
	if !leerJSON(respuesta, solicitud, &datos) {
		return
	}
	if datos.UsuarioID < 1 || datos.ProductoID < 1 || datos.Cantidad < 1 {
		fallo(respuesta, 400, "Usuario, producto y cantidad deben ser enteros positivos")
		return
	}
	if api.aws != nil {
		pedido, err := api.aws.crear(solicitud.Context(), Pedido{
			UsuarioID: datos.UsuarioID, ProductoID: datos.ProductoID, Cantidad: datos.Cantidad,
			Estado: "pendiente", Fecha: time.Now().UTC().Format(time.RFC3339),
		})
		if err != nil {
			errorBase(respuesta, err)
			return
		}
		jsonRespuesta(respuesta, 201, pedido)
		return
	}
	fila := api.base.QueryRowContext(solicitud.Context(), `
        INSERT INTO pedidos (usuario_id, producto_id, cantidad, estado, fecha)
        VALUES (?, ?, ?, 'pendiente', ?) RETURNING `+campos,
		datos.UsuarioID, datos.ProductoID, datos.Cantidad, time.Now().UTC().Format(time.RFC3339))
	responderPedido(respuesta, 201, fila)
}

func (api API) pedidoPorID(respuesta http.ResponseWriter, solicitud *http.Request) {
	id, err := strconv.ParseInt(solicitud.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		fallo(respuesta, 400, "ID inválido")
		return
	}

	contexto := solicitud.Context()
	switch solicitud.Method {
	case http.MethodGet, http.MethodHead:
		if api.aws != nil {
			item, err := api.aws.leer(contexto, clavePedido(id))
			if err == nil && item == nil {
				err = sql.ErrNoRows
			}
			var pedido Pedido
			if err == nil {
				err = attributevalue.UnmarshalMap(item, &pedido)
			}
			if err != nil {
				errorBase(respuesta, err)
				return
			}
			jsonRespuesta(respuesta, 200, pedido)
			return
		}
		fila := api.base.QueryRowContext(contexto, "SELECT "+campos+" FROM pedidos WHERE id = ?", id)
		responderPedido(respuesta, 200, fila)
	case http.MethodPatch:
		var datos struct {
			Estado string `json:"estado"`
		}
		if !leerJSON(respuesta, solicitud, &datos) {
			return
		}
		estado := strings.ToLower(strings.TrimSpace(datos.Estado))
		switch estado {
		case "pendiente", "enviado", "entregado", "cancelado":
			if api.aws != nil {
				pedido, err := api.aws.actualizar(contexto, id, estado)
				if err != nil {
					errorBase(respuesta, err)
					return
				}
				jsonRespuesta(respuesta, 200, pedido)
				return
			}
			fila := api.base.QueryRowContext(contexto,
				"UPDATE pedidos SET estado = ? WHERE id = ? RETURNING "+campos, estado, id)
			responderPedido(respuesta, 200, fila)
		default:
			fallo(respuesta, 400, "Estado válido: pendiente, enviado, entregado o cancelado")
		}
	case http.MethodDelete:
		if api.aws != nil {
			borrado, err := api.aws.cliente.DeleteItem(contexto, &dynamodb.DeleteItemInput{
				TableName: api.aws.tabla, Key: clavePedido(id), ReturnValues: types.ReturnValueAllOld,
			})
			if err == nil && borrado.Attributes == nil {
				err = sql.ErrNoRows
			}
			if err != nil {
				errorBase(respuesta, err)
				return
			}
			respuesta.WriteHeader(204)
			return
		}
		var eliminado int64
		err := api.base.QueryRowContext(contexto, "DELETE FROM pedidos WHERE id = ? RETURNING id", id).Scan(&eliminado)
		if err != nil {
			errorBase(respuesta, err)
			return
		}
		respuesta.WriteHeader(204)
	}
}
