const express = require('express');
const { DatabaseSync } = require('node:sqlite');
const { mkdirSync } = require('node:fs');
const { dirname } = require('node:path');

const productosDynamo = require('./dynamo');
const tablaAws = process.env.DYNAMODB_TABLE;
const productosAws = tablaAws ? productosDynamo(tablaAws) : null;

function abrirSQLite() {
  const rutaBase = process.env.DB_PATH || 'products.db';
  mkdirSync(dirname(rutaBase), { recursive: true });
  const base = new DatabaseSync(rutaBase);
  base.exec(`
    CREATE TABLE IF NOT EXISTS productos (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      nombre TEXT NOT NULL,
      precio REAL NOT NULL CHECK (precio >= 0),
      descripcion TEXT NOT NULL,
      stock INTEGER NOT NULL CHECK (stock >= 0)
    )
  `);

  return base;
}

const base = productosAws ? null : abrirSQLite();
const app = express();
app.use(express.json({ limit: '16kb' }));

const buscar = base?.prepare('SELECT * FROM productos WHERE id = ?');

function leerProducto(solicitud, respuesta, siguiente) {
  const { nombre, precio, descripcion = '', stock } = solicitud.body ?? {};
  if (typeof nombre !== 'string' || !nombre.trim() || nombre.trim().length > 120 ||
      !Number.isFinite(precio) || precio < 0 ||
      typeof descripcion !== 'string' || descripcion.length > 1000 ||
      !Number.isSafeInteger(stock) || stock < 0) {
    return respuesta.status(400).json({ error: 'Indica nombre, precio y stock válidos; la descripción es opcional' });
  }
  respuesta.locals.producto = [nombre.trim(), precio, descripcion.trim(), stock];
  siguiente();
}

app.param('productoId', (solicitud, respuesta, siguiente, valor) => {
  const productoId = Number(valor);
  if (!/^\d+$/.test(valor) || !Number.isSafeInteger(productoId) || productoId < 1) {
    return respuesta.status(400).json({ error: 'ID inválido' });
  }
  respuesta.locals.productoId = productoId;
  siguiente();
});

app.get('/health', async (solicitud, respuesta) => {
  if (productosAws) await productosAws.salud();
  else base.prepare('SELECT 1 FROM productos LIMIT 1').get();
  respuesta.json({ estado: 'ok' });
});

app.get('/productos', async (solicitud, respuesta) => {
  if (productosAws) return respuesta.json(await productosAws.listar());
  respuesta.json(base.prepare('SELECT * FROM productos ORDER BY id').all());
});

app.post('/productos', leerProducto, async (solicitud, respuesta) => {
  if (productosAws) return respuesta.status(201).json(await productosAws.crear(respuesta.locals.producto));
  const resultado = base.prepare(
    'INSERT INTO productos (nombre, precio, descripcion, stock) VALUES (?, ?, ?, ?)'
  ).run(...respuesta.locals.producto);
  respuesta.status(201).json(buscar.get(resultado.lastInsertRowid));
});

app.get('/productos/:productoId', async (solicitud, respuesta) => {
  const { productoId } = respuesta.locals;
  const producto = productosAws ? await productosAws.buscar(productoId) : buscar.get(productoId);
  if (!producto) return respuesta.status(404).json({ error: 'Producto no encontrado' });
  respuesta.json(producto);
});

app.put('/productos/:productoId', leerProducto, async (solicitud, respuesta) => {
  const { producto, productoId } = respuesta.locals;
  if (productosAws) {
    const actualizado = await productosAws.actualizar(productoId, producto);
    if (!actualizado) return respuesta.status(404).json({ error: 'Producto no encontrado' });
    return respuesta.json(actualizado);
  }
  const resultado = base.prepare(
    'UPDATE productos SET nombre = ?, precio = ?, descripcion = ?, stock = ? WHERE id = ?'
  ).run(...producto, productoId);
  if (!resultado.changes) return respuesta.status(404).json({ error: 'Producto no encontrado' });
  respuesta.json(buscar.get(productoId));
});

app.delete('/productos/:productoId', async (solicitud, respuesta) => {
  const { productoId } = respuesta.locals;
  const eliminado = productosAws ? await productosAws.eliminar(productoId) :
    base.prepare('DELETE FROM productos WHERE id = ?').run(productoId).changes;
  if (!eliminado) return respuesta.status(404).json({ error: 'Producto no encontrado' });
  respuesta.status(204).end();
});

app.use((solicitud, respuesta) => respuesta.status(404).json({ error: 'Ruta no encontrada' }));
app.use((error, solicitud, respuesta, siguiente) => {
  if (error.status === 400) return respuesta.status(400).json({ error: 'JSON inválido' });
  if (error.status === 413) return respuesta.status(413).json({ error: 'Cuerpo demasiado grande' });
  console.error(error);
  respuesta.status(500).json({ error: 'Error interno' });
});

app.listen(8003, '0.0.0.0', () => console.log('Products API en el puerto 8003'));
