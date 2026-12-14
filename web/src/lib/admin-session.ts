import { useOutletContext } from "react-router"

type AdminSession = {
  signedIn: boolean | null
  setSignedIn: (signedIn: boolean) => void
}

export function useAdminSession() {
  return useOutletContext<AdminSession>()
}
