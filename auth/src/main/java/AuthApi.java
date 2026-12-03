import com.google.gson.Gson;
import com.google.gson.GsonBuilder;
import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import com.google.gson.JsonParseException;
import com.google.gson.Strictness;
import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;

import javax.crypto.SecretKeyFactory;
import javax.crypto.spec.PBEKeySpec;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.SQLException;
import java.time.Instant;
import java.util.Locale;
import java.util.Map;

import software.amazon.awssdk.core.exception.SdkException;

public class AuthApi {
    private static AuthDynamo authDynamo;
    private static final Gson JSON = new GsonBuilder().setStrictness(Strictness.STRICT).create();
    private static final int LIMITE_JSON = 16 * 1024;
    private static final Path RUTA_BASE = Path.of(System.getenv().getOrDefault("DB_PATH", "auth.db"));

    public static void main(String[] args) throws Exception {
        String tabla = System.getenv("DYNAMODB_TABLE");
        if (tabla == null || tabla.isBlank()) {
            Files.createDirectories(RUTA_BASE.toAbsolutePath().getParent());
            inicializarBase();
        } else {
            String correo = normalizarCorreo(System.getenv().getOrDefault("AUTH_EMAIL", "demo@ejemplo.com"));
            authDynamo = new AuthDynamo(tabla, correo, System.getenv("AUTH_PASSWORD"));
        }
        HttpServer servidor = HttpServer.create(new InetSocketAddress(8001), 0);
        servidor.createContext("/", AuthApi::atender);
        servidor.start();
        System.out.println("Auth API en el puerto 8001");
    }

    private static Connection conectar() throws SQLException {
        return DriverManager.getConnection("jdbc:sqlite:" + RUTA_BASE);
    }

    private static void inicializarBase() throws SQLException, GeneralSecurityException {
        try (var conexion = conectar(); var sql = conexion.createStatement()) {
            sql.execute("""
                CREATE TABLE IF NOT EXISTS cuentas (
                    id INTEGER PRIMARY KEY CHECK (id = 1),
                    correo TEXT NOT NULL,
                    sal BLOB NOT NULL,
                    clave_hash BLOB NOT NULL
                )
                """);
            sql.execute("""
                CREATE TABLE IF NOT EXISTS intentos_login (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    correo TEXT NOT NULL,
                    valido INTEGER NOT NULL CHECK (valido IN (0, 1)),
                    fecha TEXT NOT NULL
                )
                """);

            String correoInicial = normalizarCorreo(System.getenv().getOrDefault("AUTH_EMAIL", "demo@ejemplo.com"));
            String claveInicial = System.getenv().getOrDefault("AUTH_PASSWORD", "Demo-12345");
            if (claveValida(conexion, correoInicial, claveInicial)) {
                return;
            }

            byte[] sal = new byte[16];
            new SecureRandom().nextBytes(sal);
            try (var insertar = conexion.prepareStatement("""
                INSERT INTO cuentas (id, correo, sal, clave_hash) VALUES (1, ?, ?, ?)
                ON CONFLICT(id) DO UPDATE SET
                    correo = excluded.correo, sal = excluded.sal, clave_hash = excluded.clave_hash
                """)) {
                insertar.setString(1, correoInicial);
                insertar.setBytes(2, sal);
                insertar.setBytes(3, hashClave(claveInicial, sal));
                insertar.executeUpdate();
            }
        }
    }

    private static void atender(HttpExchange solicitud) throws IOException {
        try (solicitud) {
            try {
                switch (solicitud.getRequestURI().getPath()) {
                    case "/health" -> {
                        if (solicitud.getRequestMethod().equals("GET")) salud(solicitud);
                        else metodoInvalido(solicitud, "GET");
                    }
                    case "/login" -> {
                        if (solicitud.getRequestMethod().equals("POST")) login(solicitud);
                        else metodoInvalido(solicitud, "POST");
                    }
                    default -> responder(solicitud, 404, Map.of("error", "Ruta no encontrada"));
                }
            } catch (JsonParseException error) {
                responder(solicitud, 400, Map.of("error", "JSON inválido"));
            } catch (SQLException | GeneralSecurityException | SdkException error) {
                error.printStackTrace(System.err);
                responder(solicitud, 500, Map.of("error", "Error interno"));
            }
        }
    }

    private static void salud(HttpExchange solicitud) throws IOException, SQLException {
        if (authDynamo == null) {
            try (var conexion = conectar(); var sql = conexion.createStatement()) {
                sql.execute("SELECT 1 FROM intentos_login LIMIT 1");
            }
        } else {
            authDynamo.salud();
        }
        responder(solicitud, 200, Map.of("estado", "ok"));
    }


    private static void login(HttpExchange solicitud)
        throws IOException, SQLException, GeneralSecurityException {
        byte[] cuerpo = solicitud.getRequestBody().readNBytes(LIMITE_JSON + 1);
        if (cuerpo.length > LIMITE_JSON) {
            responder(solicitud, 413, Map.of("error", "Cuerpo demasiado grande"));
            return;
        }
        JsonObject datos = JSON.fromJson(new String(cuerpo, StandardCharsets.UTF_8), JsonObject.class);
        String correo = normalizarCorreo(leerTexto(datos, "correo"));
        String clave = leerTexto(datos, "clave");
        if (correo.isBlank() || correo.length() > 254 || clave.isEmpty() || clave.length() > 128) {
            responder(solicitud, 400, Map.of("error", "Indica correo y clave válidos"));
            return;
        }
        boolean valido = authDynamo == null ? validarYRegistrar(correo, clave) : authDynamo.login(correo, clave);
        responder(solicitud, valido ? 200 : 401, Map.of(
            "valido", valido,
            "mensaje", valido ? "Credenciales válidas" : "Credenciales inválidas"
        ));
    }

    private static boolean validarYRegistrar(String correo, String clave)
        throws SQLException, GeneralSecurityException {
        try (var conexion = conectar()) {
            boolean valido = claveValida(conexion, correo, clave);
            try (var insertar = conexion.prepareStatement(
                "INSERT INTO intentos_login (correo, valido, fecha) VALUES (?, ?, ?)"
            )) {
                insertar.setString(1, correo);
                insertar.setBoolean(2, valido);
                insertar.setString(3, Instant.now().toString());
                insertar.executeUpdate();
            }
            return valido;
        }
    }

    private static boolean claveValida(Connection conexion, String correo, String clave)
        throws SQLException, GeneralSecurityException {
        try (var buscar = conexion.prepareStatement("SELECT sal, clave_hash FROM cuentas WHERE correo = ?")) {
            buscar.setString(1, correo);
            try (var cuenta = buscar.executeQuery()) {
                if (!cuenta.next()) {
                    hashClave(clave, new byte[16]);
                    return false;
                }
                return MessageDigest.isEqual(cuenta.getBytes("clave_hash"), hashClave(clave, cuenta.getBytes("sal")));
            }
        }
    }


    static byte[] hashClave(String clave, byte[] sal) throws GeneralSecurityException {
        var parametros = new PBEKeySpec(clave.toCharArray(), sal, 600_000, 256);
        try {
            return SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256").generateSecret(parametros).getEncoded();
        } finally {
            parametros.clearPassword();
        }
    }

    private static String normalizarCorreo(String correo) {
        return correo.strip().toLowerCase(Locale.ROOT);
    }

    private static String leerTexto(JsonObject datos, String campo) {
        JsonElement valor = datos == null ? null : datos.get(campo);
        return valor != null && valor.isJsonPrimitive() && valor.getAsJsonPrimitive().isString()
            ? valor.getAsString() : "";
    }

    private static void metodoInvalido(HttpExchange solicitud, String permitido) throws IOException {
        solicitud.getResponseHeaders().set("Allow", permitido);
        responder(solicitud, 405, Map.of("error", "Método no permitido"));
    }

    private static void responder(HttpExchange solicitud, int codigo, Map<String, ?> datos) throws IOException {
        byte[] cuerpo = JSON.toJson(datos).getBytes(StandardCharsets.UTF_8);
        solicitud.getResponseHeaders().set("Content-Type", "application/json; charset=utf-8");
        solicitud.sendResponseHeaders(codigo, cuerpo.length);
        solicitud.getResponseBody().write(cuerpo);
    }
}
