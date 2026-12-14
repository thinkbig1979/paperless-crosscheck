# Setting up the amount field in Paperless-ngx

Paperless cross-check matches bank transactions to documents by amount and date. Paperless-ngx has no built-in amount field, so you add one as a custom field and fill it in for your invoices and receipts. This guide covers that setup.

Menu names below are from Paperless-ngx 2.x. They can differ slightly between versions.

## What you need

- Paperless-ngx with custom fields and workflows (version 2.0 or later).
- A Paperless user that can view documents and custom fields, and can create them if you follow steps 1 and 2.

## 1. Create the custom field

1. In the sidebar, open **Manage → Custom Fields** and click **Create**.
2. Set **Name** to `Total`. Any name works: you choose the field in the app.
3. Set **Data type** to **Monetary**. The app only lists fields of this type.
4. If your version offers **Default currency**, set it to the currency of most of your invoices, for example `EUR`.
5. Save.

The app uses the default currency for amounts stored without one. When a transaction and a document both state a currency and they differ, they never match. Without a default currency, an amount stored without one can match a transaction in any currency.

## 2. Add the field to new documents automatically

A workflow can add the empty `Total` field to every new invoice and receipt, so you only have to fill in the amount.

1. Open **Manage → Workflows** and click **Create**.
2. Give it a name, for example `Add Total to invoices`.
3. Add a **trigger** of type **Document Added**. If your version offers a document type filter, limit it to your invoice and receipt document types. Without a filter, every new document gets the field. That does no harm, but it adds noise to the app's *Documents missing an amount* tab.
4. Add an **action** of type **Assignment**, and under custom fields select `Total`.
5. Save.

The workflow only applies to documents added after it exists.

## 3. Add the field to existing documents

1. Open **Documents** and filter on your invoice and receipt document types, or on the period you want to check.
2. Select the documents.
3. In the bulk edit bar, open **Custom fields**, select `Total` and apply.

## 4. Fill in the amounts

Paperless does not read the amount from a document by itself. Open each document's details page and enter the amount in the `Total` field.

Enter the amount the way it appears on your bank statement:

- **The total including VAT**, as paid. A net amount will not match the payment.
- **A positive number**, also for credit notes and refunds. The app compares amounts without their sign.
- **The invoice's currency.** If you paid in another currency, for example a USD invoice paid from a EUR account, the amounts differ and the document will not match. Look for it in the *Documents without a payment* tab.

An invoice paid in parts, or several invoices paid in one transfer, will not match either, because the app pairs one transaction with one document.

To find documents that still need an amount, filter the document list on the `Total` custom field having no value. The exact filter wording depends on your Paperless version. After a check, the app's *Documents missing an amount* tab lists them too.

### Filling amounts automatically

Community tools such as [paperless-gpt](https://github.com/icereed/paperless-gpt) and [paperless-ai](https://github.com/clusterzx/paperless-ai) use a language model to process the OCR text of your documents. Check each tool's documentation for whether, and how, it can fill a custom field. They are separate projects with their own setup. Spot-check any amounts they write: a wrong amount leads to a wrong match or a missed one.

## 5. Check the document dates

The app compares the transaction date with the document's **date** in Paperless (the *created* date, shown as *Date created* on the details page), not the date you uploaded it. Paperless takes this date from the document's content, and it can pick the wrong one. If a document should match but sits outside the date window, check its date first.

## 6. Connect the app

1. Create an API token: open your profile (user menu, top right) and generate an **API Auth Token**.
2. In the app, enter the Paperless URL and the token, and click **Connect**.
3. Choose your field under **Amount field**.

## Troubleshooting

| Symptom | Cause |
|---|---|
| "The server has no monetary custom field" | No custom field of type Monetary exists, or the token's user cannot see it. Follow step 1. |
| The amount field list is empty | Same as above. Fields of other types, such as Number or String, are not listed. |
| A document is never matched, and not listed in the document tabs | The document does not have the `Total` field. Documents without the field are treated as non-invoices: they are never matched and never listed under *Documents without a payment* or *Documents missing an amount*. They can still appear in the *Reference found* column. Add the field (step 3). |
| A document is listed under *Documents missing an amount* | It has the field, but no value. Fill it in (step 4). |
| A transaction stays unmatched although its document exists | Compare the amounts, currencies and dates. The *Closest same amount* column shows a candidate that was outside the date window or already paired. Widen the **Date window** or check the document's date (step 5). |
