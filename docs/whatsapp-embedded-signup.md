# WhatsApp Embedded Signup

With Embedded Signup, each company on a Masaar server connects its own WhatsApp Business
number. The company signs in with Meta from **Settings → WhatsApp number**, and Meta bills the
company directly for its messages. The server runs one Meta app as a *Tech Provider*.

## What you need from Meta

1. A Meta app of type **Business**, with the **WhatsApp** product added.
2. **Business verification** of the business portfolio that owns the app.
3. **App review** for the `whatsapp_business_messaging` and `whatsapp_business_management`
   permissions, and Tech Provider status. Until then, only people with a role on the app can
   complete signup.
4. A **Facebook Login for Business** configuration for WhatsApp Embedded Signup. Choosing the
   WhatsApp products sets it to the current Embedded Signup version. Copy its configuration ID.
5. The app's **webhook** pointed at `https://<api host>/webhooks/whatsapp`, with your
   `WA_VERIFY_TOKEN`, and subscribed to the `messages` and `account_update` fields.
6. Your web app's domain in the app's **allowed domains** for the JavaScript SDK, served over
   HTTPS.

Meta limits how many new businesses a Tech Provider can onboard per week until the app's access
is verified. Check the current limit in the app dashboard before a launch.

## Server settings

| Variable | Value |
| --- | --- |
| `WA_APP_ID` | The Meta app ID |
| `WA_APP_SECRET` | The app secret. It signs webhooks and is used for the code exchange |
| `WA_EMBEDDED_SIGNUP_CONFIG_ID` | The Facebook Login for Business configuration ID |
| `WA_API_VERSION` | A current Graph API version, for example `v21.0` |
| `WA_TOKEN_KEY` | Optional. Seals the companies' tokens. Defaults to `TWO_FACTOR_KEY`, then `JWT_SECRET` |

`WA_PHONE_NUMBER_ID` and `WA_ACCESS_TOKEN` are optional. When they are set, that number belongs
to `APP_COMPANY_ID` only. Every other company connects its own number.

Back up `WA_TOKEN_KEY`, or whichever key it falls back to. If it changes, the stored tokens can no
longer be opened, and every company has to connect its number again.

## What happens when a company connects

1. The browser runs Meta's signup and gets a code plus the Messaging account and number IDs.
2. The server exchanges the code for the business's token. The code is valid for a few minutes.
3. The server checks that the number is on that Messaging account.
4. It subscribes the app to the account's webhooks.
5. It registers the number for the Cloud API with a random two-step PIN. This step is skipped for
   numbers that stay in the WhatsApp Business app (coexistence).
6. It stores the token and PIN sealed, and attaches any earlier conversations on that number.

A number can be connected to one company at a time. Disconnecting forgets the token, stops the
webhooks, and keeps the conversations.

## Limits

- Message templates are not yet managed from Masaar. Create them in WhatsApp Manager.
- There is no limit on numbers per company yet.
- Meta's `ACCOUNT_OFFBOARDED` event carries no account ID and is ignored. Disconnect such a number
  from the settings page.
