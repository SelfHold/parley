package dev.selfhold.parley

import android.Manifest
import android.accounts.Account
import android.accounts.AccountManager
import android.content.ContentProviderOperation
import android.content.ContentResolver
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.ContactsContract
import android.provider.ContactsContract.CommonDataKinds.Email
import android.provider.ContactsContract.CommonDataKinds.Organization
import android.provider.ContactsContract.CommonDataKinds.Phone
import android.provider.ContactsContract.CommonDataKinds.StructuredName
import android.provider.ContactsContract.Data
import android.provider.ContactsContract.RawContacts
import dev.selfhold.parley.mobilebind.Mobilebind
import org.json.JSONArray
import org.json.JSONObject
import java.security.MessageDigest

/**
 * The phone book for the core (mobilebind.PhoneBook): it reads and edits
 * the device's contacts and keeps the people only Parley's accounts know
 * as raw contacts of its own account ([ACCOUNT_TYPE], [Authenticator]),
 * so that the dialer and other apps see them. Turned on and off from
 * Settings (the "dev.selfhold.parley/contacts" channel); off removes that
 * account and with it every entry Parley wrote.
 *
 * Contacts are JSON of the core's model.Contact. A contact's id is the
 * aggregate contact id; an avatar ref is "p:<contact id>:<photo id>".
 */
class PhoneBook(context: Context) : dev.selfhold.parley.mobilebind.PhoneBook {
    private val app = context.applicationContext
    private val cr: ContentResolver = app.contentResolver

    companion object {
        const val ACCOUNT_TYPE = "dev.selfhold.parley"
        private const val ACCOUNT_NAME = "Parley"
        private const val PREFS = "contacts"
        private const val ENABLED = "phone_book"

        val PERMISSIONS = arrayOf(Manifest.permission.READ_CONTACTS, Manifest.permission.WRITE_CONTACTS)

        fun granted(context: Context) = PERMISSIONS.all {
            context.checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED
        }

        fun enabled(context: Context) =
            context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getBoolean(ENABLED, false)

        /** Attaches the phone book to the core when it is on and allowed (at start). */
        fun attach(context: Context) {
            if (enabled(context) && granted(context)) Mobilebind.setPhoneBook(PhoneBook(context))
        }

        /** Turns phone book sync on (the permissions granted) or off. */
        fun setEnabled(context: Context, on: Boolean) {
            context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putBoolean(ENABLED, on).apply()
            if (on && granted(context)) {
                Mobilebind.setPhoneBook(PhoneBook(context))
            } else {
                Mobilebind.setPhoneBook(null)
                // Parley's entries go with its account.
                val am = AccountManager.get(context)
                am.getAccountsByType(ACCOUNT_TYPE).forEach { am.removeAccountExplicitly(it) }
            }
        }

        private fun asSyncAdapter(uri: Uri): Uri = uri.buildUpon()
            .appendQueryParameter(ContactsContract.CALLER_IS_SYNCADAPTER, "true")
            .appendQueryParameter(RawContacts.ACCOUNT_NAME, ACCOUNT_NAME)
            .appendQueryParameter(RawContacts.ACCOUNT_TYPE, ACCOUNT_TYPE)
            .build()
    }

    private val account = Account(ACCOUNT_NAME, ACCOUNT_TYPE)

    // --- reading ----------------------------------------------------------

    /** Raw contact ids of Parley's own entries. */
    private fun ownRaw(): Set<Long> {
        val out = HashSet<Long>()
        cr.query(
            RawContacts.CONTENT_URI, arrayOf(RawContacts._ID),
            "${RawContacts.ACCOUNT_TYPE} = ?", arrayOf(ACCOUNT_TYPE), null,
        )?.use { c -> while (c.moveToNext()) out.add(c.getLong(0)) }
        return out
    }

    private class Entry(val id: Long) {
        var first = ""
        var last = ""
        var org = ""
        var avatar = ""
        val phones = LinkedHashMap<String, JSONObject>()
        val emails = LinkedHashMap<String, JSONObject>()

        fun json(): JSONObject = JSONObject()
            .put("id", id.toString())
            .put("first_name", first).put("last_name", last).put("org", org).put("avatar", avatar)
            .put("phones", JSONArray(phones.values)).put("emails", JSONArray(emails.values))
    }

    private fun value(v: String, label: String) = JSONObject().put("value", v).put("label", label)

    private fun read(onlyContact: Long? = null): List<Entry> {
        val own = ownRaw()
        val entries = LinkedHashMap<Long, Entry>()
        val projection = arrayOf(
            Data.CONTACT_ID, Data.RAW_CONTACT_ID, Data.MIMETYPE,
            Data.DATA1, Data.DATA2, Data.DATA3,
        )
        var sel = "${Data.MIMETYPE} IN (?, ?, ?, ?)"
        val args = mutableListOf(
            StructuredName.CONTENT_ITEM_TYPE, Phone.CONTENT_ITEM_TYPE,
            Email.CONTENT_ITEM_TYPE, Organization.CONTENT_ITEM_TYPE,
        )
        if (onlyContact != null) {
            sel += " AND ${Data.CONTACT_ID} = ?"
            args.add(onlyContact.toString())
        }
        cr.query(Data.CONTENT_URI, projection, sel, args.toTypedArray(), "${Data.CONTACT_ID}, ${Data.RAW_CONTACT_ID}")?.use { c ->
            while (c.moveToNext()) {
                if (c.getLong(1) in own) continue
                val e = entries.getOrPut(c.getLong(0)) { Entry(c.getLong(0)) }
                val d1 = c.getString(3) ?: ""
                when (c.getString(2)) {
                    StructuredName.CONTENT_ITEM_TYPE -> if (e.first.isEmpty() && e.last.isEmpty()) {
                        e.first = c.getString(4) ?: ""
                        e.last = c.getString(5) ?: ""
                        if (e.first.isEmpty() && e.last.isEmpty()) e.first = d1
                    }
                    Phone.CONTENT_ITEM_TYPE -> if (d1.isNotBlank()) {
                        val label = Phone.getTypeLabel(app.resources, c.getInt(4), c.getString(5) ?: "").toString()
                        e.phones.putIfAbsent(d1.filter { it.isDigit() || it == '+' }, value(d1, label))
                    }
                    Email.CONTENT_ITEM_TYPE -> if (d1.isNotBlank()) {
                        val label = Email.getTypeLabel(app.resources, c.getInt(4), c.getString(5) ?: "").toString()
                        e.emails.putIfAbsent(d1.trim().lowercase(), value(d1.trim(), label))
                    }
                    Organization.CONTENT_ITEM_TYPE -> if (e.org.isEmpty()) e.org = d1
                }
            }
        }
        cr.query(
            ContactsContract.Contacts.CONTENT_URI,
            arrayOf(ContactsContract.Contacts._ID, ContactsContract.Contacts.PHOTO_ID),
            "${ContactsContract.Contacts.PHOTO_ID} > 0", null, null,
        )?.use { c ->
            while (c.moveToNext()) entries[c.getLong(0)]?.avatar = "p:${c.getLong(0)}:${c.getLong(1)}"
        }
        return entries.values.toList()
    }

    override fun list(): String = JSONArray(read().map { it.json() }).toString()

    override fun photo(ref: String): ByteArray {
        val id = ref.split(':').getOrNull(1)?.toLongOrNull() ?: throw IllegalArgumentException("bad photo ref")
        val uri = ContentUris.withAppendedId(ContactsContract.Contacts.CONTENT_URI, id)
        return ContactsContract.Contacts.openContactPhotoInputStream(cr, uri, true)?.use { it.readBytes() }
            ?: throw IllegalStateException("no photo")
    }

    // --- editing ------------------------------------------------------------

    private fun dataRows(ops: ArrayList<ContentProviderOperation>, raw: Long?, backRef: Int, c: JSONObject, uri: Uri) {
        fun insert(): ContentProviderOperation.Builder {
            val b = ContentProviderOperation.newInsert(uri)
            return if (raw != null) b.withValue(Data.RAW_CONTACT_ID, raw) else b.withValueBackReference(Data.RAW_CONTACT_ID, backRef)
        }
        val first = c.optString("first_name")
        val last = c.optString("last_name")
        if (first.isNotEmpty() || last.isNotEmpty()) {
            ops.add(
                insert().withValue(Data.MIMETYPE, StructuredName.CONTENT_ITEM_TYPE)
                    .withValue(StructuredName.GIVEN_NAME, first).withValue(StructuredName.FAMILY_NAME, last).build(),
            )
        }
        c.optJSONArray("phones")?.let { a ->
            for (i in 0 until a.length()) {
                val v = a.getJSONObject(i)
                val (type, label) = phoneType(v.optString("label"))
                ops.add(
                    insert().withValue(Data.MIMETYPE, Phone.CONTENT_ITEM_TYPE).withValue(Phone.NUMBER, v.optString("value"))
                        .withValue(Phone.TYPE, type).withValue(Phone.LABEL, label).build(),
                )
            }
        }
        c.optJSONArray("emails")?.let { a ->
            for (i in 0 until a.length()) {
                val v = a.getJSONObject(i)
                val (type, label) = emailType(v.optString("label"))
                ops.add(
                    insert().withValue(Data.MIMETYPE, Email.CONTENT_ITEM_TYPE).withValue(Email.ADDRESS, v.optString("value"))
                        .withValue(Email.TYPE, type).withValue(Email.LABEL, label).build(),
                )
            }
        }
        val org = c.optString("org")
        if (org.isNotEmpty()) {
            ops.add(insert().withValue(Data.MIMETYPE, Organization.CONTENT_ITEM_TYPE).withValue(Organization.COMPANY, org).build())
        }
    }

    private fun phoneType(label: String): Pair<Int, String?> = when (label.lowercase()) {
        "mobile", "мобильный" -> Phone.TYPE_MOBILE to null
        "home", "домашний" -> Phone.TYPE_HOME to null
        "work", "рабочий" -> Phone.TYPE_WORK to null
        "" -> Phone.TYPE_MOBILE to null
        else -> Phone.TYPE_CUSTOM to label
    }

    private fun emailType(label: String): Pair<Int, String?> = when (label.lowercase()) {
        "home", "домашний" -> Email.TYPE_HOME to null
        "work", "рабочий" -> Email.TYPE_WORK to null
        "" -> Email.TYPE_OTHER to null
        else -> Email.TYPE_CUSTOM to label
    }

    /** The raw contact of an aggregate contact to change: the first one not Parley's. */
    private fun editableRaw(contact: Long): Long? {
        cr.query(
            RawContacts.CONTENT_URI, arrayOf(RawContacts._ID, RawContacts.ACCOUNT_TYPE),
            "${RawContacts.CONTACT_ID} = ? AND ${RawContacts.DELETED} = 0", arrayOf(contact.toString()), RawContacts._ID,
        )?.use { c ->
            while (c.moveToNext()) if (c.getString(1) != ACCOUNT_TYPE) return c.getLong(0)
        }
        return null
    }

    override fun save(contact: String): String {
        val c = JSONObject(contact)
        val ops = ArrayList<ContentProviderOperation>()
        val id = c.optString("id").toLongOrNull()
        val raw: Long
        if (id == null) {
            // A contact of the device itself, in no account.
            ops.add(
                ContentProviderOperation.newInsert(RawContacts.CONTENT_URI)
                    .withValue(RawContacts.ACCOUNT_TYPE, null).withValue(RawContacts.ACCOUNT_NAME, null).build(),
            )
            dataRows(ops, null, 0, c, Data.CONTENT_URI)
            val res = cr.applyBatch(ContactsContract.AUTHORITY, ops)
            raw = ContentUris.parseId(res[0].uri ?: throw IllegalStateException("not saved"))
        } else {
            raw = editableRaw(id) ?: throw IllegalStateException("this contact cannot be changed")
            ops.add(
                ContentProviderOperation.newDelete(Data.CONTENT_URI)
                    .withSelection(
                        "${Data.RAW_CONTACT_ID} = ? AND ${Data.MIMETYPE} IN (?, ?, ?, ?)",
                        arrayOf(
                            raw.toString(), StructuredName.CONTENT_ITEM_TYPE, Phone.CONTENT_ITEM_TYPE,
                            Email.CONTENT_ITEM_TYPE, Organization.CONTENT_ITEM_TYPE,
                        ),
                    ).build(),
            )
            dataRows(ops, raw, 0, c, Data.CONTENT_URI)
            cr.applyBatch(ContactsContract.AUTHORITY, ops)
        }
        var contactId = id ?: 0L
        cr.query(ContentUris.withAppendedId(RawContacts.CONTENT_URI, raw), arrayOf(RawContacts.CONTACT_ID), null, null, null)
            ?.use { q -> if (q.moveToFirst()) contactId = q.getLong(0) }
        return (read(contactId).firstOrNull()?.json() ?: c.put("id", contactId.toString())).toString()
    }

    override fun delete(id: String) {
        val cid = id.toLongOrNull() ?: throw IllegalArgumentException("bad contact id")
        cr.delete(ContentUris.withAppendedId(ContactsContract.Contacts.CONTENT_URI, cid), null, null)
    }

    // --- Parley's own entries -----------------------------------------------

    private fun ensureAccount() {
        val am = AccountManager.get(app)
        if (am.getAccountsByType(ACCOUNT_TYPE).isEmpty()) {
            am.addAccountExplicitly(account, null, null)
            // Shown in the contacts app without a group.
            cr.insert(
                asSyncAdapter(ContactsContract.Settings.CONTENT_URI),
                android.content.ContentValues().apply {
                    put(ContactsContract.Settings.ACCOUNT_NAME, ACCOUNT_NAME)
                    put(ContactsContract.Settings.ACCOUNT_TYPE, ACCOUNT_TYPE)
                    put(ContactsContract.Settings.UNGROUPED_VISIBLE, 1)
                },
            )
            ContentResolver.setIsSyncable(account, ContactsContract.AUTHORITY, 1)
        }
    }

    private fun hash(o: JSONObject): String {
        val d = MessageDigest.getInstance("SHA-256").digest(o.toString().toByteArray())
        return d.joinToString("") { "%02x".format(it) }.take(32)
    }

    override fun mirror(people: String) {
        ensureAccount()
        val want = LinkedHashMap<String, JSONObject>()
        JSONArray(people).let { a -> for (i in 0 until a.length()) a.getJSONObject(i).let { want[it.getString("id")] = it } }
        // What is there: source id (the person) → raw id and hash.
        val have = HashMap<String, Pair<Long, String>>()
        cr.query(
            asSyncAdapter(RawContacts.CONTENT_URI), arrayOf(RawContacts._ID, RawContacts.SOURCE_ID, RawContacts.SYNC1),
            "${RawContacts.ACCOUNT_TYPE} = ?", arrayOf(ACCOUNT_TYPE), null,
        )?.use { c -> while (c.moveToNext()) have[c.getString(1) ?: ""] = c.getLong(0) to (c.getString(2) ?: "") }

        val ops = ArrayList<ContentProviderOperation>()
        fun flush() {
            if (ops.isNotEmpty()) cr.applyBatch(ContactsContract.AUTHORITY, ops)
            ops.clear()
        }
        for ((source, row) in have) {
            val p = want[source]
            if (p == null || hash(p) != row.second) {
                ops.add(ContentProviderOperation.newDelete(ContentUris.withAppendedId(asSyncAdapter(RawContacts.CONTENT_URI), row.first)).build())
                if (ops.size >= 400) flush()
            }
        }
        flush()
        for ((source, p) in want) {
            val h = hash(p)
            if (have[source]?.second == h) continue
            val back = ops.size
            ops.add(
                ContentProviderOperation.newInsert(asSyncAdapter(RawContacts.CONTENT_URI))
                    .withValue(RawContacts.ACCOUNT_NAME, ACCOUNT_NAME).withValue(RawContacts.ACCOUNT_TYPE, ACCOUNT_TYPE)
                    .withValue(RawContacts.SOURCE_ID, source).withValue(RawContacts.SYNC1, h).build(),
            )
            dataRows(ops, null, back, p, asSyncAdapter(Data.CONTENT_URI))
            // A batch takes up to 500 operations.
            if (ops.size >= 400) flush()
        }
        flush()
    }
}
