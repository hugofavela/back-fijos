# API de escaneo de FijosFlow

El servidor Go valida la sesión de Firebase o la clave de integración, optimiza fotos y extrae datos con OpenRouter. En el flujo asistido la app guarda el gasto. En el flujo automático Go lo registra en Firestore.

[Desplegar en Railway desde GitHub y conectar el iPhone](RAILWAY.md)

## Configuración y arranque

1. Instala Go 1.26 o posterior. Si aún no existe `.env`, copia `.env.example` a `.env`. Define `OPENROUTER_API_KEY` y un modelo con entrada de imagen y salida estructurada en `OPENROUTER_MODEL`.
2. Configura [Application Default Credentials de Firebase Admin](https://firebase.google.com/docs/admin/setup). En Google Cloud usa la identidad del servicio. Para desarrollo local puedes usar `gcloud auth application-default login` con una cuenta autorizada o apuntar `GOOGLE_APPLICATION_CREDENTIALS` a un archivo de cuenta de servicio fuera del repositorio. La identidad necesita acceso a transacciones de lectura y escritura en la base de Firestore configurada. No compartas credenciales con Vite.
3. Verifica que `FIREBASE_PROJECT_ID` y `RECEIPT_FIRESTORE_DATABASE` coincidan con `src/firebase.ts` de fijo-app. Los valores predeterminados ya coinciden. Ejecuta desde esta carpeta.

```powershell
go run ./cmd/server
```

En producción usa HTTPS y configura `CORS_ALLOWED_ORIGINS` con los orígenes permitidos separados por comas. Reserva `FIREBASE_AUTH_EMULATOR_HOST` y `FIRESTORE_EMULATOR_HOST` exclusivamente para pruebas locales.

## API

- `GET /health` informa el estado del servidor, el modelo y los límites. No ejecuta un análisis.
- `POST /api/v1/receipts/analyze` requiere `Authorization: Bearer <Firebase ID token>` y un formulario multipart con `image` o `file` en JPG, PNG o WebP de hasta 5 MB por defecto. Responde con `receipt` y `metadata`. Un documento que no es ticket devuelve `receipt.is_receipt = false`.
- Go obtiene el UID del token verificado. Cada imagen válida reserva una solicitud antes de consultar al proveedor, incluso si este falla. La transacción en `receipt_quotas/{uid}` conserva los campos `day`, `count` y `updatedAt`. El límite por día UTC es `RECEIPT_DAILY_LIMIT` (30 por defecto).
- Una sesión ausente o inválida devuelve 401. Al agotar la cuota se devuelve 429 con `daily_limit`. Si falla la verificación de la cuota se devuelve 503 sin llamar al proveedor.

## Registro externo

Las rutas siguientes usan el prefijo `/api/v1/receipts`. Todas requieren el encabezado `Authorization: Bearer …`. Usa HTTPS fuera del equipo local.

| Método y ruta | Credencial | Resultado |
| --- | --- | --- |
| GET /keys | ID token de Firebase | Metadatos de las claves propias |
| POST /keys | ID token de Firebase | Envía `{"name":"Atajo de iPhone"}`. Devuelve `key` y `token` una vez |
| DELETE /keys/{id} | ID token de Firebase | Revocación individual, 204 |
| POST /analyze | ID token de Firebase | Análisis asistido sin registrar el gasto |
| POST /analyze-and-save | Clave personal o ID token de Firebase | Formulario con foto, guardado y respuesta corta |

Cada usuario puede tener hasta 20 claves activas. Se guarda un hash del secreto aleatorio y metadatos de uso en `integration_keys`. El UID se obtiene de la credencial validada. La cuenta de servicio necesita permisos de consulta de usuarios de Firebase Auth y acceso transaccional a la base de Firestore indicada. Mantén `integration_keys`, `receipt_index` y `receipt_quotas` inaccesibles a los clientes de Firestore.

La respuesta incluye `status`, `expenseId`, `message` y, para altas nuevas, concepto, monto, fecha y motivos de revisión si los hay. El código 201 indica `saved` o `needs_review`. Un 200 con `duplicate` identifica un registro anterior. Un 422 rechaza una imagen que no corresponde a un ticket. Los errores se encuentran en `error.code` y `error.message`.

El gasto, historial e índices se escriben en una sola transacción. El índice por usuario verifica la huella SHA-256 de la foto antes del análisis y vuelve a comprobarla al guardar. También compara comercio, sucursal, fecha, folio, caja e importe si hay datos suficientes. Reintentos simultáneos o fotos distintas pueden consumir más de un análisis, aun cuando se guarde una sola compra. No se guarda la foto. La copia enviada al proveedor se vuelve a codificar sin EXIF.

Se marca pendiente ante una diferencia mayor de dos centavos, fecha inválida o futura, importes incompletos, falta de comercio o método, productos dudosos, más de 200 renglones, baja calidad, alertas de la IA, confianza inferior al 85 % o moneda distinta de MXN. La fecha ausente usa el día de registro en `RECEIPT_TIMEZONE`, por defecto `America/Ciudad_Juarez`. El día de cuota se mantiene en UTC. Un total ilegible se almacena como null.

## Contenedor para Cloud Run o Railway

Construye el Dockerfile desde la carpeta de back-fijos. El contenedor escucha en PORT, incluye las zonas horarias y limita a un análisis simultáneo por instancia para reducir el uso de memoria. Ajusta los límites tras medir con tus fotos. No incluyas archivos .env ni claves en el contexto de compilación. Nunca configures los emuladores en servidores públicos.

- Cloud Run. Configura facturación por solicitud, mínimo de cero instancias, concurrencia 1, 1 vCPU, 512 MiB como punto de partida y tiempo de espera de 180 segundos. Usa una [identidad de servicio](https://docs.cloud.google.com/run/docs/securing/service-identity) con los permisos anteriores y un secreto para OPENROUTER_API_KEY. El punto de entrada HTTPS debe admitir solicitudes de Atajos, con autenticación en la aplicación.
- Railway. Configura OPENROUTER_API_KEY y, si no dispones de credenciales predeterminadas, FIREBASE_SERVICE_ACCOUNT_JSON como variable secreta de servidor con el JSON de una cuenta de servicio. No lo incluyas en el frontend, los logs ni el repositorio. Usa /health para verificar el arranque.
- En ambos casos comprueba FIREBASE_PROJECT_ID, RECEIPT_FIRESTORE_DATABASE, OPENROUTER_MODEL, RECEIPT_TIMEZONE y CORS_ALLOWED_ORIGINS. Compila fijo-app con VITE_RECEIPT_API_URL apuntando al origen HTTPS de Go o usa un proxy del mismo origen para todas las rutas.

## Seguridad y límites

- Firebase Admin verifica la sesión y comprueba [revocaciones](https://firebase.google.com/docs/auth/admin/manage-sessions) y usuarios deshabilitados. La validación de sesión requiere acceso de lectura a Firebase Auth. Las claves externas siguen limitadas al registro automático.
- `RECEIPT_ALLOWED_UIDS` limita el uso del escáner y las rutas de claves a los UID de Firebase indicados, separados por comas. Es opcional. Una cuenta excluida recibe 403. Para acceso personal configura esta variable en Railway antes de conectar la rama.
- Se admite una imagen por formulario en `image` o `file`, con hasta 16 partes y el límite de 5 MiB por defecto. Se rechazan imágenes de más de 40 millones de píxeles o 65 535 píxeles por lado. El servicio procesa la subida en memoria.
- Además de la cuota diaria por usuario, cada instancia admite ráfagas de 24 solicitudes con recuperación de 8 por segundo. El código 429 con `request_limit` indica este límite temporal. Las peticiones OPTIONS y la ruta de salud quedan excluidas. Las operaciones de claves admiten 8 solicitudes simultáneas por instancia.
- Las solicitudes a OpenRouter requieren HTTPS fuera del equipo local, no siguen redirecciones y comparten un tiempo máximo entre intentos. El servidor evita registrar direcciones IP, rutas con datos variables, trazas y cuerpos de respuesta del proveedor.
- Usa juntos los emuladores de Auth y Firestore, exclusivamente en local. En Railway y Cloud Run se rechazan tanto los emuladores como el comodín de CORS. Las claves de servicio permanecen en las variables secretas del alojamiento.

## Pruebas

```powershell
go test ./...
go vet ./...
go test ./internal/httpapi -run '^$' -bench BenchmarkReceipt -benchmem
```

Para probar con Postman, importa `postman/receipt-analyzer.postman_collection.json`, configura `firebase_id_token` para analizar o `integration_key` para analizar y guardar en un entorno local privado y adjunta la foto. La segunda opción escribe en la base de datos configurada. Las solicitudes contra el proveedor real pueden generar cargos. La prueba de integración con emuladores se describe en el README de fijo-app.
