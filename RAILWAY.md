# FijosFlow en Railway desde GitHub

Publica únicamente **back-fijos** desde un repositorio privado de GitHub. El servidor recibe la foto del iPhone, llama a OpenRouter y guarda el gasto en tu base actual de Firestore. Firebase sigue gestionando usuarios y datos. No necesitas crear una base en Railway ni activar Cloud Run.

## 1. Preparar un repositorio privado

Abre [Railway](https://railway.com/dashboard) y revisa tu plan. Si el periodo de prueba indica **Limited Trial**, la salida a Internet puede estar restringida y afectar a Firebase u OpenRouter. Revisa la verificación de tu cuenta. El [plan Free](https://docs.railway.com/pricing/free-plan) tiene 5 USD de recursos mensuales. Si finaliza la prueba y se detiene el servicio, selecciona Free y vuelve a desplegarlo. La IA se factura por separado.

Crea en GitHub un repositorio **privado** llamado `back-fijos`, vacío y sin un README generado. Si ya tienes un repositorio para este backend, utiliza su rama y remoto existentes. Los siguientes comandos son para una carpeta aún sin Git. No uses la raíz de fijo-app ni el Escritorio completo.

```powershell
Set-Location 'C:\Users\hugoa\Desktop\back-fijos'
go test ./...
go vet ./...
git init -b main
git add -- .gitignore .dockerignore .railwayignore .gcloudignore .env.example Dockerfile railway.toml go.mod go.sum cmd internal README.md RAILWAY.md
git diff --cached --name-only
git diff --cached --check
```

Revisa la lista antes de confirmar. No deben aparecer credenciales, fotos, archivos de `bin` ni ningún `.env` real. En la plantilla solo debe haber ejemplos. Sustituye TU_USUARIO por tu usuario u organización en GitHub.

```powershell
git commit -m "Preparar la API de tickets para Railway"
git remote add origin https://github.com/TU_USUARIO/back-fijos.git
git push -u origin main
```

En Railway crea un proyecto vacío llamado **fijosflow** y agrega un servicio vacío **back-fijos**. Si ya tienes un servicio para la API, reutilízalo. Configura primero las credenciales y después conecta el repositorio en el paso 4.

## 2. Dar acceso a la base actual

En la [consola de Firebase](https://console.firebase.google.com/project/gen-lang-client-0990066366/overview), verifica que el proyecto sea el correcto y que las reglas **publicadas** de Firestore protejan las colecciones internas. Compara con `fijo-app/firestore.rules`. Los clientes no deben poder leer ni escribir en `integration_keys`, `receipt_index` ni `receipt_quotas`. Revisa quién puede registrarse en Firebase Auth. La cuota de análisis es por usuario y cada usuario autenticado puede consumir crédito del proveedor.

1. En [Cuentas de servicio](https://console.cloud.google.com/iam-admin/serviceaccounts?project=gen-lang-client-0990066366), crea una cuenta dedicada llamada `fijos-railway`. Puedes omitir los permisos durante la creación y asignarlos en el paso siguiente.
2. En [IAM del proyecto](https://console.cloud.google.com/iam-admin/iam?project=gen-lang-client-0990066366), selecciona **Otorgar acceso** e introduce el correo de esa cuenta. Asigna el rol de lector de Firebase Authentication (`roles/firebaseauth.viewer`) para verificar que el usuario sigue activo.
3. Agrega por separado el rol Cloud Datastore User (`roles/datastore.user`) a la misma cuenta. En este rol agrega una condición IAM llamada `SoloFijos` y usa el editor de expresiones. Guarda esta condición solo para el rol de datos. [Acceso por base de Firestore](https://firebase.google.com/docs/firestore/manage-databases)

```text
resource.name == "projects/gen-lang-client-0990066366/databases/ai-studio-controldegastosf-a3fcc06e-8857-4e81-9c89-03d592b93ea1"
```

4. En la cuenta de servicio abre **Claves → Agregar clave → Crear clave nueva → JSON**. Guarda el archivo en un lugar privado fuera de los dos proyectos. Una [clave de servicio](https://docs.cloud.google.com/iam/docs/keys-create-delete) permite actuar como esa cuenta. Si tu organización impide crearla, no desactives la política. Consulta con su administrador qué identidad externa admite.

## 3. Configurar las variables antes del despliegue

En Railway abre **fijosflow → back-fijos → Variables**. Usa **Raw Editor** para agregar solo estos valores de configuración. Si ya tienes otras variables necesarias, consérvalas.

```dotenv
FIREBASE_PROJECT_ID=gen-lang-client-0990066366
RECEIPT_FIRESTORE_DATABASE=ai-studio-controldegastosf-a3fcc06e-8857-4e81-9c89-03d592b93ea1
RECEIPT_TIMEZONE=America/Ciudad_Juarez
RECEIPT_DAILY_LIMIT=30
OPENROUTER_MODEL=openai/gpt-6-luna
OPENROUTER_APP_TITLE=FijosFlow
CORS_ALLOWED_ORIGINS=http://localhost:3100
READ_TIMEOUT=45s
OPENROUTER_TIMEOUT=90s
```

Para restringir el consumo a tu cuenta personal, copia tu UID desde Firebase Authentication → Usuarios y agrega `RECEIPT_ALLOWED_UIDS` con ese valor en Railway. Usa el UID de producción de Firebase, nunca el correo, la clave del atajo ni el UID de un emulador. Puedes incluir varios UID separados por comas. Si omites esta variable, cualquier usuario autenticado válido del proyecto conserva el acceso al escáner y a sus propias claves.

El modelo corresponde al que usaba el servidor local. Si cambiaste de modelo en OpenRouter usa aquí el nuevo identificador. Para usar también un frontend publicado, agrega su origen exacto separado por coma, por ejemplo `http://localhost:3100,https://tu-web.example`. No agregues rutas ni una barra al final. El iPhone se conecta directamente al servidor.

Agrega los dos secretos **uno por uno** con **New Variable** en el servicio de Go.

| Nombre | Valor |
| --- | --- |
| `OPENROUTER_API_KEY` | Solo el valor de la clave de OpenRouter que se encuentra en el archivo local `back-fijos\.env`. |
| `FIREBASE_SERVICE_ACCOUNT_JSON` | El contenido completo del JSON de la cuenta dedicada, desde la primera llave hasta la última, sin comillas exteriores. Conserva los escapes `\n` de la clave privada. |

No pegues el JSON en el editor de variables por líneas. Usa el campo individual de valor. Si prefieres compactar el JSON, hazlo localmente en un editor de confianza. Evita conversores web. No uses la ruta local del archivo como valor. En el menú de cada secreto selecciona [Seal](https://docs.railway.com/variables) para ocultar su contenido. Una vez sellado tendrás que reemplazarlo si necesitas corregirlo.

Aplica los cambios pendientes del servicio. Railway asigna `PORT`. Deja libres los comandos de compilación y arranque. No configures `GOOGLE_APPLICATION_CREDENTIALS`, `FIRESTORE_EMULATOR_HOST` ni `FIREBASE_AUTH_EMULATOR_HOST`. Nunca envíes estos secretos a Vite, al iPhone ni a un chat.

## 4. Publicar el backend y generar su dominio

En el servicio **back-fijos** abre **Settings → Source** y conecta el repositorio privado. Concede acceso a la aplicación de GitHub de Railway únicamente al repositorio que necesitas. Selecciona la rama `main` y la raíz del repositorio. Aplica los cambios y espera al estado activo.

El archivo `railway.toml` selecciona el Dockerfile y la [comprobación de salud](https://docs.railway.com/deployments/healthchecks) en `/health`. El despliegue por Git usa los archivos confirmados. `.railwayignore` solo filtra la subida de la CLI. Railway puede [redesplegar automáticamente](https://docs.railway.com/deployments/github-autodeploys) cuando envías cambios a la rama conectada. Protege la rama de producción y revisa el código antes de integrarlo.

En **Settings → Networking → Public Networking** pulsa [Generate Domain](https://docs.railway.com/networking/public-networking). Usa el puerto que Railway detecte para el proceso. Si debes elegirlo manualmente, consulta el campo `addr` del mensaje de inicio del servidor. Copia la URL HTTPS completa sin rutas.

## 5. Probar el servicio

Sustituye el ejemplo por tu URL real. Mantén abierta la ventana para el paso siguiente.

```powershell
$Url = 'https://TU-SERVICIO.up.railway.app'
Invoke-RestMethod -Uri "$Url/health"
curl.exe -i -X POST "$Url/api/v1/receipts/analyze-and-save"
Write-Output "$Url/api/v1/receipts/analyze-and-save"
```

El primer comando de red debe mostrar `status = ok`. El segundo debe responder **401** en JSON porque se envía sin clave. Estas pruebas no generan análisis de IA. La última línea muestra la dirección del atajo. La conexión real con Firestore y OpenRouter se comprueba en los pasos siguientes.

## 6. Crear la clave de integración

Abre una segunda instancia local del frontend con Firebase real. El emulador del puerto 3000 puede seguir funcionando sin interferir. Ejecuta en la misma terminal del paso anterior.

```powershell
Set-Location 'C:\Users\hugoa\Desktop\fijo-app'
$env:VITE_RECEIPT_API_URL = $Url
node.exe .\node_modules\vite\bin\vite.js --host localhost --port 3100 --strictPort
```

1. Entra en [http://localhost:3100](http://localhost:3100) e inicia sesión con tu cuenta habitual. Si falla por dominio no autorizado, comprueba `localhost` en la configuración de Firebase Authentication.
2. Abre **Configuración → Integraciones → Cómo configurar Atajos de iPhone**. Verifica que el destino HTTPS corresponda a tu servicio en Railway.
3. Crea una clave llamada **Atajo de iPhone** y copia el valor completo que empieza con `ff_`. Solo se muestra una vez. Una clave creada en el emulador no servirá en producción.

Si ya tienes un sitio publicado, configura también `VITE_RECEIPT_API_URL` en su entorno de compilación con la URL HTTPS del servicio sin rutas. Verifica CORS en el paso 3 y vuelve a compilar y publicar tu frontend. Este paso es independiente del atajo.

## 7. Configurar Atajos

Abre [PROMPT-ATAJO.txt](../fijo-app/PROMPT-ATAJO.txt) en la carpeta de fijo-app. Sustituye la URL de ejemplo por la última línea del paso 5. Mantén `TU_CLAVE` en la descripción que pegarás en Atajos → +. Tras generar el atajo, revisa que solo llame a tu dominio y edita el encabezado en la acción **Obtener contenido de URL**. Debe quedar `Authorization` con el valor `Bearer ff_…`, incluido el espacio. No compartas el atajo con la clave incorporada.

Verifica **POST → Formulario → Archivo → image** y que la entrada sea el JPEG convertido. Prueba con un ticket que sí quieras registrar. La foto se procesa mediante OpenRouter y su proveedor. El servidor y FijosFlow no archivan el original. La primera llamada puede tardar más si el servicio estaba dormido.

| Resultado | Qué revisar |
| --- | --- |
| `saved` | Busca el gasto en el mes de la compra. |
| `needs_review` | Revisa Gastos generales → Pendientes de revisión. Solo suma al confirmarlo. |
| `duplicate` | Ya se había registrado. |
| 401 al usar el atajo | Confirma el prefijo Bearer y que la clave proceda de la cuenta real. |
| 413 o 422 | Reduce el JPEG o toma una foto legible del ticket completo. |
| 429 | Comprueba la cuota y si hay otro análisis en proceso. |
| 502 o 503 | Revisa los registros de Railway, el acceso a OpenRouter, las credenciales y los roles de Firebase. |

Si se pierde la conexión, revisa tus movimientos antes de tomar otra foto. Una vez verificado el flujo, puedes cerrar Vite con Ctrl+C y cerrar esa terminal. El iPhone seguirá funcionando aunque apagues la PC.
