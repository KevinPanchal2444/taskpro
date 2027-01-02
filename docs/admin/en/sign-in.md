# Single sign-on

People can sign in with the account that they have in your organisation already: with Microsoft Entra ID, Google Workspace, Okta, Keycloak, or any other service that speaks OpenID Connect. In Taskpro such a service is called a provider. You need to be an instance administrator, and nothing has to be written into `taskpro.env`.

## Connect a provider

1. In Taskpro, open the menu of your name and then **Administration**, **Sign-in**, **Add provider**. At the top stands the address to enter at the provider. Copy it. It looks like this:

   ```
   https://tasks.example.com/api/v1/auth/oidc/callback
   ```

2. Register Taskpro at your provider: [Entra ID](#microsoft-entra-id), [Google Workspace](#google-workspace), [Okta](#okta) or [Keycloak](#keycloak). You get three things there: the address of the provider, a client ID and a client secret.
3. Fill them in, and add the domains of your mail addresses, such as `example.com`. Save. The provider is added, and nobody sees it yet.
4. In the menu beside it, press **Try it**. Taskpro looks whether the address, the keys, the clocks and the secret are right, and says for each what to change.
5. Press **Switch on**, and sign in with it once yourself, in a private window. Only this shows that everything is right. Tell the others afterwards.

Your own account is not connected by itself, because it looks after the server. Connect it under **Account**, **Security**.

## Whose account is it?

Somebody who signs in with a provider for the first time may have an account in Taskpro already. Taskpro connects the two only if nobody could have cheated:

| Question | Otherwise |
|---|---|
| Does the address have one of your domains? | The person connects the provider in their own account, under **Security** |
| Has the provider confirmed the address, or do you vouch for it? | The same |
| Does the account look after the server? | It is never connected by itself |
| Can the person sign in here in another way, with a password or another provider? | They sign in that way once, and press **Connect** under **Account**, **Security** |
| Is the account connected with another person of this provider? | It stays with that one |

So if your people have passwords already, tell them to connect the provider themselves, once. Whoever is connected gets a mail. Do this before you [switch passwords off](administration.md#sign-in): a provider never opens by itself an account that has a password.

A provider speaks for the people of its domains. So make only those people administrators whom you would trust with the accounts of everybody.

Afterwards only the lasting number of the person at the provider counts. They keep their account if their address changes, and somebody who gets their old address later does not get into it.

**Only we give out addresses in this directory.** Tick this box only if it is true. Entra ID does not say whether an address is confirmed, so without the tick nobody from there is connected by themselves. If anybody outside your administration can set the address of an account there, they could write the address of a colleague into theirs and sign in here as that colleague.

**Make an account for people who have none.** They get one at their first sign-in, if their address passes the same questions. Choose a workspace for them, or invite them as usual.

## When somebody leaves

Close their account at the provider, and they cannot sign in with it any more. Two things still work then: a session that has begun, for up to seven days, and a password in Taskpro, if they have set one. So also [deactivate the account](administration.md#people). That counts at once. The same is true after you switch a provider off or remove it: sessions that have begun go on for up to seven days.

Taskpro does not ask for the second step of a provider and does not check it. Demand it there.

## When the provider does not answer

Passwords in Taskpro work without it. Keep at least one instance administrator with a password, and keep that password in a safe place. Somebody who has none sets one with **Forgot your password?** That also takes their providers away from the account, and they connect them again under **Account**, **Security**.

If nobody gets in, make a link for a new password on the machine:

```
docker compose exec server taskpro admin password-link ann@example.com
```

## Microsoft Entra ID

Written from Microsoft's documentation. We have not tried it with a real directory yet, and names of buttons may have changed.

1. In the [Entra admin center](https://entra.microsoft.com): **App registrations**, **New registration**. Choose the accounts of **this organizational directory only**. As redirect URI choose **Web** and paste the address from Taskpro.
2. On the page of the application stand the **Application (client) ID** and the **Directory (tenant) ID**. The address of the provider is this, with your directory ID in it:

   ```
   https://login.microsoftonline.com/DIRECTORY-ID/v2.0
   ```

   Taskpro refuses `common`, `organizations` and `consumers` in its place, because with them people of every organisation could come.
3. **Certificates & secrets**, **New client secret**. Copy its **Value** at once, because it is shown only now. The Secret ID is something else. Write down when it ends: on that day nobody can sign in with Entra ID until you enter a new one.
4. **Token configuration**, **Add optional claim**, **ID**, **auth_time** and **email**. Without **auth_time**, Taskpro cannot know when somebody last signed in there. Then people without a password cannot confirm sensitive changes.
5. In Taskpro, tick **Only we give out addresses in this directory** if it is true.

People need an address in the field for mail of their account there. Without one, Taskpro cannot know who they are at their first sign-in.

## Google Workspace

Written from Google's documentation. We have not tried it with a real organisation yet, and names of buttons may have changed.

1. In the [Google Cloud console](https://console.cloud.google.com), choose or make a project of your organisation. Open **Google Auth Platform**, and as audience choose **Internal**.
2. **Clients**, **Create client**, **Web application**. Under **Authorized redirect URIs** paste the address from Taskpro. Copy the client ID and the client secret.
3. The address of the provider is always this:

   ```
   https://accounts.google.com
   ```

Anybody can have a Google account with any address. So Taskpro lets somebody in by their address only if Google says that the account belongs to an organisation with one of your domains. The tick changes nothing about this.

To confirm a sensitive change, Google lets people choose their account again but does not always ask for the password.

## Okta

Written from Okta's documentation. We have not tried it with a real organisation yet, and names of buttons may have changed.

1. In the Admin Console: **Applications**, **Create App Integration**, **OIDC - OpenID Connect**, **Web Application**.
2. Under **Sign-in redirect URIs** paste the address from Taskpro. Choose who may use the application, and save.
3. On the page **General** stand the client ID and the client secret.
4. The address of the provider is that of your organisation, without `-admin` and without anything behind it:

   ```
   https://your-company.okta.com
   ```

   If you use an authorization server of your own, take the issuer that stands there, such as `https://your-company.okta.com/oauth2/default`.

## Keycloak

Tested with Keycloak 26.8.4. The same test runs every night.

1. In the administration of your realm: **Clients**, **Create client**. Type **OpenID Connect**, client ID `taskpro`.
2. Switch **Client authentication** on, and leave **Standard flow** on. All other flows can be off.
3. Under **Valid redirect URIs** paste the address from Taskpro. Save.
4. The client secret stands on the page **Credentials**.
5. The address of the provider holds the name of your realm:

   ```
   https://keycloak.example.com/realms/your-realm
   ```

In Keycloak, people need an address for which **Email verified** is on.

## A provider in your own network

Taskpro does not ask addresses inside your network unless you allow it. Name the network in `taskpro.env`:

```
TASKPRO_ALLOW_PRIVATE_NETS=10.20.0.0/16
```

If the certificate of the provider comes from an authority of your own, the server must know that authority. Put one file with all certificates that the server should trust beside `compose.yaml`, let the container read it, and name it in `taskpro.env` as `SSL_CERT_FILE`. This file replaces the usual list, so the ordinary authorities must be in it too.

Then: `docker compose up -d`
