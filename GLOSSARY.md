# Glossary

- **Box**: The root storage space on disk (plain folders, never a proprietary blob format). A name in the code only: the interface says *server*.
- **Folder**: What people see everywhere. A top-level folder is private or shared and can sync with a Mac. Never call it a volume in the interface.
- **Device**: A paired Mac or phone connected to Skrin.
- **Sync folder**: A local folder on a Mac kept in sync with the server.
- **Share link**: A revocable URL (with optional password and expiry) for viewing/downloading a file or folder.
- **Drop link**: An upload-only share link so someone without an account can send files straight into a chosen folder.
- **Blocked**: An account the owner has switched off without removing it. It can't sign in, its devices stop syncing and its links are paused until it is unblocked.
- **Removed**: An account the owner has removed. It's locked out like a blocked one, and deleted for good with its private folders after 30 days unless the owner undoes it.
- **Viewer / Editor**: Per-member roles on a shared folder (read-only vs. read/write).
- **Conflict copy**: A preserved second copy created when a file is edited on two devices while offline. Hidden from normal browsing and resolved in **Conflicts**.
- **Pairing code**: A short-lived code or QR link used to connect a device without exposing engine IDs or ports.
- **Problem**: Something on the server that needs the owner's attention, such as sync stopping or a disk filling up. It shows first under **Admin**, and the owner gets one message when it starts and one when it's solved.
