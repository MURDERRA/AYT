Name:           ytc
Version:        1.0.0
Release:        1%{?dist}
Summary:        YouTube TUI client

License:        MIT
URL:            https://github.com/YOUR_USERNAME/ytc
Source0:        %{url}/archive/v%{version}/%{name}-%{version}.tar.gz

BuildRequires:  golang >= 1.21
Requires:       mpv
Requires:       yt-dlp
Requires:       chafa

%description
ytc is a terminal UI for YouTube. Features include searching, browsing
watch history, playlists and subscriptions (with browser cookie auth),
playback via mpv with a live overlay showing progress/bitrate/quality,
comments viewer, and like/dislike support.

%prep
%autosetup

%build
export CGO_ENABLED=0
go build -ldflags="-s -w -X main.version=%{version}" -o build/ytc ./

%install
install -Dm755 build/ytc %{buildroot}%{_bindir}/ytc
install -Dm644 README.md %{buildroot}%{_docdir}/%{name}/README.md

%files
%license LICENSE
%doc README.md
%{_bindir}/ytc

%changelog
* Sat Jan 01 2025 Your Name <you@example.com> - 1.0.0-1
- Initial package
