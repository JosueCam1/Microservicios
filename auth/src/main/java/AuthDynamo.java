import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.time.Instant;
import java.util.Map;
import java.util.UUID;

import software.amazon.awssdk.services.dynamodb.DynamoDbClient;
import software.amazon.awssdk.services.dynamodb.model.AttributeValue;

final class AuthDynamo {
    private final DynamoDbClient cliente = DynamoDbClient.create();
    private final String tabla;
    private final String correo;
    private final byte[] sal = new byte[16];
    private final byte[] claveHash;

    AuthDynamo(String tabla, String correo, String clave) throws GeneralSecurityException {
        if (clave == null || clave.isBlank()) {
            throw new IllegalStateException("Configura AUTH_PASSWORD para la cuenta de AWS");
        }
        this.tabla = tabla;
        this.correo = correo;
        new SecureRandom().nextBytes(sal);
        claveHash = AuthApi.hashClave(clave, sal);
    }

    void salud() {
        cliente.getItem(peticion -> peticion.tableName(tabla).key(Map.of("pk", texto("salud"))));
    }

    boolean login(String correoRecibido, String clave) throws GeneralSecurityException {
        boolean claveCorrecta = MessageDigest.isEqual(claveHash, AuthApi.hashClave(clave, sal));
        boolean valido = correo.equals(correoRecibido) && claveCorrecta;
        cliente.putItem(peticion -> peticion.tableName(tabla).item(Map.of(
            "pk", texto("intento#" + UUID.randomUUID()),
            "correo", texto(correoRecibido),
            "valido", AttributeValue.builder().bool(valido).build(),
            "fecha", texto(Instant.now().toString())
        )));
        return valido;
    }

    private static AttributeValue texto(String valor) {
        return AttributeValue.builder().s(valor).build();
    }
}
